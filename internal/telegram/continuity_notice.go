package telegram

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"log/slog"
	"strings"
	"time"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/memorycontext"
)

const continuityNoticeStatusTimeout = time.Second

type continuityNoticeKey struct {
	chatID   int64
	threadID int
	userID   int64
}

type continuityNoticeState struct {
	inflightSession string
	notifiedSession string
	generation      uint64
}

type continuityTurnToken struct {
	Generation  uint64 `json:"g"`
	SessionFile string `json:"s"`
	Evidence    bool   `json:"e"`
	Seq         uint64 `json:"n"`
}

func decodeContinuityTurnToken(token string) (continuityTurnToken, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return continuityTurnToken{}, false
	}
	var payload continuityTurnToken
	if err := json.Unmarshal(raw, &payload); err != nil {
		return continuityTurnToken{}, false
	}
	return payload, true
}

// rememberContinuityBeforeTurn snapshots whether this conversation's session
// already had accepted handoff evidence before the turn. Only evidence first
// obtained during the turn may trigger the automatic confirmed notice; the
// snapshot also distinguishes a new session file from old history.
func (bc *BotController) rememberContinuityBeforeTurn(chatID int64, threadID int, userID int64, isPrivateChat bool) string {
	if bc == nil || bc.memoryProvider == nil {
		return ""
	}
	key := continuityNoticeKey{chatID: chatID, threadID: threadID, userID: userID}
	sessionFile := ""
	hadEvidence := false
	if scope, linkedSession, ok := bc.continuityNoticeScope(chatID, threadID, userID, isPrivateChat); ok {
		sessionFile = linkedSession
		_, found, metrics, err := memorycontext.ReadHandoffConfirmationWithMetrics(sessionFile, scope)
		if err == nil && found {
			hadEvidence = true
		}
		slog.Info("continuity pre-turn scan",
			"duration_ms", metrics.DurationMs,
			"bytes_read", metrics.BytesRead,
			"entries_read", metrics.EntriesRead,
			"truncated", metrics.Truncated,
			"outcome", metrics.Outcome,
			"errors", metrics.Errors,
		)
	}
	bc.continuityMu.Lock()
	bc.continuityTurnSeq++
	if bc.continuityStates == nil {
		bc.continuityStates = make(map[continuityNoticeKey]*continuityNoticeState)
	}
	state := bc.continuityStates[key]
	if state == nil {
		state = &continuityNoticeState{}
		bc.continuityStates[key] = state
	}
	payload := continuityTurnToken{
		Generation:  state.generation,
		SessionFile: sessionFile,
		Evidence:    hadEvidence,
		Seq:         bc.continuityTurnSeq,
	}
	bc.continuityMu.Unlock()
	raw, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

func (bc *BotController) clearContinuityNoticeState(chatID int64, threadID int, userID int64) {
	if bc == nil {
		return
	}
	key := continuityNoticeKey{chatID: chatID, threadID: threadID, userID: userID}
	bc.continuityMu.Lock()
	if state := bc.continuityStates[key]; state != nil {
		state.generation++
		state.inflightSession = ""
		state.notifiedSession = ""
	}
	bc.continuityMu.Unlock()
}

// onTelegramTurnComplete sends the automatic continuity notice best-effort
// after a successful turn. Provider access, timeout, and delivery happen off
// the reply path and never change turn errors.
func (bc *BotController) onTelegramTurnComplete(chatID int64, threadID int, userID int64, isPrivateChat bool, turnCorrelation string) {
	if bc == nil {
		return
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("telegram: continuity notice panic chat=%d thread=%d: %v", chatID, threadID, r)
			}
		}()
		line, ok := bc.continuityNoticeForTurn(chatID, threadID, userID, isPrivateChat, turnCorrelation)
		if !ok {
			return
		}
		bc.sendContinuityNotice(chatID, threadID, line)
	}()
}

func (bc *BotController) continuityNoticeScope(chatID int64, threadID int, userID int64, isPrivateChat bool) (memorycontext.Scope, string, bool) {
	if bc == nil || bc.sessions == nil {
		return memorycontext.Scope{}, "", false
	}
	cwd := bc.currentCwdForContext(chatID, threadID, userID, isPrivateChat)
	scope, err := memorycontext.ResolveScope(cwd, userID, chatID, threadID, "")
	if err != nil || !scope.HasProject() {
		return memorycontext.Scope{}, "", false
	}
	sessionFile := bc.sessions.GetSession(chatID, threadID, userID)
	if strings.TrimSpace(sessionFile) == "" {
		return memorycontext.Scope{}, "", false
	}
	return scope, sessionFile, true
}

// continuityNoticeForTurn resolves the presentation-only state and returns a
// notice line when the conversation has a confirmed resume, an unknown signal,
// or an unavailable memory source. Absence of context returns no notice.
func (bc *BotController) continuityNoticeForTurn(chatID int64, threadID int, userID int64, isPrivateChat bool, turnCorrelation string) (string, bool) {
	if bc == nil || bc.memoryProvider == nil {
		return "", false
	}
	payload, ok := decodeContinuityTurnToken(turnCorrelation)
	if !ok {
		return "", false
	}
	key := continuityNoticeKey{chatID: chatID, threadID: threadID, userID: userID}
	scope, sessionFile, ok := bc.continuityNoticeScope(chatID, threadID, userID, isPrivateChat)
	if !ok {
		return "", false
	}
	bc.continuityMu.Lock()
	state := bc.continuityStates[key]
	if state == nil || state.generation != payload.Generation {
		bc.continuityMu.Unlock()
		return "", false
	}
	if state.notifiedSession == sessionFile || state.inflightSession == sessionFile {
		bc.continuityMu.Unlock()
		return "", false
	}
	if payload.SessionFile == sessionFile && payload.Evidence {
		bc.continuityMu.Unlock()
		return "", false
	}
	state.inflightSession = sessionFile
	generation := state.generation
	bc.continuityMu.Unlock()

	releaseInflight := true
	defer func() {
		if !releaseInflight {
			return
		}
		bc.continuityMu.Lock()
		current := bc.continuityStates[key]
		if current == state && state.generation == generation && state.inflightSession == sessionFile {
			state.inflightSession = ""
		}
		bc.continuityMu.Unlock()
	}()

	status, err := bc.queryContinuityStatus(scope)
	var continuity memorycontext.Continuity
	if err != nil {
		log.Printf("telegram: continuity notice status error chat=%d thread=%d: %v", chatID, threadID, err)
		continuity = memorycontext.Continuity{
			State:   memorycontext.ContinuityUnavailable,
			Project: scope.ProjectRef(),
		}
	} else {
		continuity = memorycontext.ResolveContinuity(scope, sessionFile, status)
	}
	if continuity.State == memorycontext.ContinuityNone {
		return "", false
	}
	if bc.sessions == nil || bc.sessions.GetSession(chatID, threadID, userID) != sessionFile {
		return "", false
	}

	notify, keepReleasing := bc.finishContinuityNotice(key, state, sessionFile, generation)
	releaseInflight = keepReleasing
	if !notify {
		return "", false
	}
	return formatContinuityLine(continuity), true
}

func (bc *BotController) finishContinuityNotice(key continuityNoticeKey, state *continuityNoticeState, sessionFile string, generation uint64) (bool, bool) {
	bc.continuityMu.Lock()
	defer bc.continuityMu.Unlock()
	current := bc.continuityStates[key]
	if current != state || state.generation != generation {
		return false, true
	}
	if state.notifiedSession == sessionFile {
		state.inflightSession = ""
		return false, false
	}
	state.notifiedSession = sessionFile
	state.inflightSession = ""
	return true, false
}

type continuityStatusResult struct {
	status memorycontext.Status
	err    error
}

func (bc *BotController) queryContinuityStatus(scope memorycontext.Scope) (memorycontext.Status, error) {
	provider := bc.memoryProvider
	if provider == nil {
		return memorycontext.Status{}, fmt.Errorf("memory provider unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), continuityNoticeStatusTimeout)
	defer cancel()
	results := make(chan continuityStatusResult, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				results <- continuityStatusResult{err: fmt.Errorf("continuity status panic: %v", r)}
			}
		}()
		status, err := provider.Status(ctx, scope)
		results <- continuityStatusResult{status: status, err: err}
	}()
	select {
	case <-ctx.Done():
		return memorycontext.Status{}, fmt.Errorf("continuity status timeout: %w", ctx.Err())
	case result := <-results:
		return result.status, result.err
	}
}

func (bc *BotController) sendContinuityNotice(chatID int64, threadID int, text string) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("telegram: continuity notice panic: %v", r)
		}
	}()
	sender := bc.deliverySender
	if sender == nil {
		if bc.bot == nil || bc.offline {
			return
		}
		sender = bc.bot
	}
	if sender == nil {
		return
	}
	if _, err := sendTextWithSender(sender, &telebot.Chat{ID: chatID}, text, telegramMessageLimit, threadID); err != nil {
		log.Printf("telegram: continuity notice failed chat=%d thread=%d: %v", chatID, threadID, err)
	}
}
