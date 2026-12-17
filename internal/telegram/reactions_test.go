package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"gopkg.in/telebot.v3"
)

type fakeReactionCall struct {
	chatID    string
	messageID string
	emoji     string
}

type fakeTelegramAPI struct {
	mu                  sync.Mutex
	reactionStatus      int
	reactionDescription string
	sendCalls           []map[string]any
	reactionCalls       []fakeReactionCall
	onSend              func()
	onReaction          func(chatID, messageID, emoji string)
	dropReaction        bool
	server              *httptest.Server
}

func newFakeTelegramAPI(t *testing.T, status int) *fakeTelegramAPI {
	t.Helper()
	api := &fakeTelegramAPI{reactionStatus: status}
	if status == http.StatusBadRequest {
		api.reactionDescription = "Bad Request: REACTION_INVALID"
	} else if status == http.StatusInternalServerError {
		api.reactionDescription = "Internal Server Error"
	}
	api.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/bottest-token/sendMessage":
			api.mu.Lock()
			api.sendCalls = append(api.sendCalls, body)
			onSend := api.onSend
			api.mu.Unlock()
			if onSend != nil {
				onSend()
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"result": map[string]any{
					"message_id": 900,
					"chat":       map[string]any{"id": 1, "type": "private"},
					"date":       1700000000,
					"text":       "ok",
				},
			})
		case "/bottest-token/setMessageReaction":
			call := fakeReactionCall{chatID: fmtAny(body["chat_id"]), messageID: fmtAny(body["message_id"])}
			if raw, ok := body["reaction"].(string); ok {
				var reactions []struct {
					Type  string `json:"type"`
					Emoji string `json:"emoji"`
				}
				_ = json.Unmarshal([]byte(raw), &reactions)
				if len(reactions) > 0 {
					call.emoji = reactions[0].Emoji
				}
			}
			api.mu.Lock()
			api.reactionCalls = append(api.reactionCalls, call)
			status := api.reactionStatus
			description := api.reactionDescription
			drop := api.dropReaction
			onReaction := api.onReaction
			api.mu.Unlock()
			if onReaction != nil {
				onReaction(call.chatID, call.messageID, call.emoji)
			}
			if drop {
				if hijacker, ok := w.(http.Hijacker); ok {
					if conn, _, err := hijacker.Hijack(); err == nil {
						_ = conn.Close()
						return
					}
				}
				return
			}
			if status == http.StatusOK {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": true})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":          false,
				"error_code":  status,
				"description": description,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(api.server.Close)
	return api
}

func fmtAny(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func (a *fakeTelegramAPI) counts() (sends, reactions int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.sendCalls), len(a.reactionCalls)
}

func (a *fakeTelegramAPI) lastReaction() fakeReactionCall {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.reactionCalls[len(a.reactionCalls)-1]
}

func (a *fakeTelegramAPI) reactions() []fakeReactionCall {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]fakeReactionCall, len(a.reactionCalls))
	copy(out, a.reactionCalls)
	return out
}

func newReactionTestBot(t *testing.T, serverURL string) *telebot.Bot {
	t.Helper()
	bot, err := telebot.NewBot(telebot.Settings{
		URL:     serverURL,
		Token:   "test-token",
		Offline: true,
		Client:  &http.Client{Timeout: 2 * time.Second},
	})
	if err != nil {
		t.Fatal(err)
	}
	return bot
}

func newReactionTestController(bot *telebot.Bot) *BotController {
	bc := newTestBotController()
	bc.bot = bot
	return bc
}

func usageUpdateContext(bot *telebot.Bot, chatID int64, messageID int) telebot.Context {
	return bot.NewContext(telebot.Update{Message: &telebot.Message{
		ID:     messageID,
		Chat:   &telebot.Chat{ID: chatID, Type: telebot.ChatPrivate},
		Sender: &telebot.User{ID: 1234},
		Text:   "/usage",
	}})
}

func waitForReactionJobs(t *testing.T) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		reactionJobs.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("reaction jobs did not finish")
	}
}

func resetReactionSuppression() {
	reactionSuppression.mu.Lock()
	reactionSuppression.keys = nil
	reactionSuppression.mu.Unlock()
}

func suppressedReactionCount() int {
	reactionSuppression.mu.Lock()
	defer reactionSuppression.mu.Unlock()
	return len(reactionSuppression.keys)
}

func isReactionSuppressed(key reactionKey) bool {
	reactionSuppression.mu.Lock()
	defer reactionSuppression.mu.Unlock()
	for _, existing := range reactionSuppression.keys {
		if existing == key {
			return true
		}
	}
	return false
}

func resetReactionTestState(t *testing.T) *bytes.Buffer {
	t.Helper()
	waitForReactionJobs(t)
	resetReactionSuppression()
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(old) })
	return &buf
}

func TestReactionUsagePath(t *testing.T) {
	logs := resetReactionTestState(t)
	api := newFakeTelegramAPI(t, http.StatusBadRequest)
	bot := newReactionTestBot(t, api.server.URL)
	bc := newReactionTestController(bot)

	if err := bc.handleUsageCommand(usageUpdateContext(bot, 501, 11)); err != nil {
		t.Fatalf("handleUsageCommand() error: %v", err)
	}
	waitForReactionJobs(t)

	sends, reactions := api.counts()
	if sends != 1 {
		t.Fatalf("sendMessage calls = %d, want 1 usage response", sends)
	}
	if reactions != 1 {
		t.Fatalf("setMessageReaction calls = %d, want 1", reactions)
	}
	call := api.lastReaction()
	if call.emoji == "✅" || call.emoji != confirmationReactionEmoji {
		t.Fatalf("confirmation reaction emoji = %q, want supported %q (not ✅)", call.emoji, confirmationReactionEmoji)
	}
	if call.emoji == "" || call.emoji == "✅" {
		t.Fatalf("confirmation reaction emoji = %q is not supported", call.emoji)
	}
	if !strings.Contains(logs.String(), "REACTION_INVALID") {
		t.Fatalf("expected one REACTION_INVALID log, got %q", logs.String())
	}
}

func TestReactionSlowDoesNotBlock(t *testing.T) {
	resetReactionTestState(t)
	api := newFakeTelegramAPI(t, http.StatusOK)
	sendSeen := make(chan struct{}, 1)
	reactionStarted := make(chan struct{})
	reactionRelease := make(chan struct{})
	api.onSend = func() {
		select {
		case sendSeen <- struct{}{}:
		default:
		}
	}
	api.onReaction = func(string, string, string) {
		close(reactionStarted)
		<-reactionRelease
	}
	bot := newReactionTestBot(t, api.server.URL)
	bc := newReactionTestController(bot)

	done := make(chan error, 1)
	go func() {
		done <- bc.handleUsageCommand(usageUpdateContext(bot, 502, 12))
	}()
	select {
	case <-sendSeen:
	case <-time.After(3 * time.Second):
		t.Fatal("sendMessage was not called")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("handleUsageCommand() error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("usage handler blocked on the slow reaction")
	}
	select {
	case <-reactionStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("reaction worker did not start the slow request")
	}
	close(reactionRelease)
	waitForReactionJobs(t)

	sends, reactions := api.counts()
	if sends != 1 || reactions != 1 {
		t.Fatalf("calls = sends:%d reactions:%d, want 1/1", sends, reactions)
	}
}

func TestReactionInvalidNoRepeat(t *testing.T) {
	logs := resetReactionTestState(t)
	api := newFakeTelegramAPI(t, http.StatusBadRequest)
	bot := newReactionTestBot(t, api.server.URL)
	bc := newReactionTestController(bot)

	if err := bc.handleUsageCommand(usageUpdateContext(bot, 601, 21)); err != nil {
		t.Fatalf("first /usage error: %v", err)
	}
	waitForReactionJobs(t)
	if sends, reactions := api.counts(); sends != 1 || reactions != 1 {
		t.Fatalf("after first invalid reaction calls = sends:%d reactions:%d, want 1/1", sends, reactions)
	}
	if strings.Count(logs.String(), "REACTION_INVALID") != 1 {
		t.Fatalf("first invalid reaction log = %q, want one REACTION_INVALID line", logs.String())
	}

	logs.Reset()
	if err := bc.handleUsageCommand(usageUpdateContext(bot, 601, 22)); err != nil {
		t.Fatalf("second /usage error: %v", err)
	}
	waitForReactionJobs(t)
	if sends, reactions := api.counts(); sends != 2 || reactions != 1 {
		t.Fatalf("repeated chat+emoji calls = sends:%d reactions:%d, want 2/1", sends, reactions)
	}
	if logs.Len() != 0 {
		t.Fatalf("repeated chat+emoji logged again: %q", logs.String())
	}

	if err := bc.handleUsageCommand(usageUpdateContext(bot, 602, 23)); err != nil {
		t.Fatalf("other chat /usage error: %v", err)
	}
	waitForReactionJobs(t)
	if sends, reactions := api.counts(); sends != 3 || reactions != 2 {
		t.Fatalf("other chat calls = sends:%d reactions:%d, want 3/2", sends, reactions)
	}
	if strings.Count(logs.String(), "REACTION_INVALID") != 1 {
		t.Fatalf("other chat reaction log = %q, want one new line", logs.String())
	}

	logs.Reset()
	msg := &telebot.Message{ID: 24, Chat: &telebot.Chat{ID: 601, Type: telebot.ChatPrivate}, Sender: &telebot.User{ID: 1234}}
	bc.reactToUserMessage(msg, "👀")
	waitForReactionJobs(t)
	if sends, reactions := api.counts(); sends != 3 || reactions != 3 {
		t.Fatalf("other emoji calls = sends:%d reactions:%d, want 3/3", sends, reactions)
	}
	if got := api.lastReaction().emoji; got != "👀" {
		t.Fatalf("other emoji reaction = %q, want 👀", got)
	}
}

func TestReactionBoundedScope(t *testing.T) {
	resetReactionTestState(t)
	for i := 0; i < maxSuppressedReactionEntries+50; i++ {
		reactionSuppression.mark(reactionKey{chatID: int64(i + 1), emoji: "🎉"})
	}
	if got := suppressedReactionCount(); got > maxSuppressedReactionEntries {
		t.Fatalf("suppressed entries = %d, want <= %d", got, maxSuppressedReactionEntries)
	}
	if isReactionSuppressed(reactionKey{chatID: 1, emoji: "🎉"}) {
		t.Fatal("oldest suppressed entry was not evicted at the cap")
	}
	if !isReactionSuppressed(reactionKey{chatID: int64(maxSuppressedReactionEntries + 50), emoji: "🎉"}) {
		t.Fatal("newest suppressed entry was not retained")
	}
	if isReactionSuppressed(reactionKey{chatID: int64(maxSuppressedReactionEntries + 50), emoji: "👀"}) {
		t.Fatal("suppression leaked to another emoji")
	}
	if isReactionSuppressed(reactionKey{chatID: 2, emoji: "🎉"}) {
		t.Fatal("suppression leaked to another chat")
	}
}

func TestReactionRealFailure(t *testing.T) {
	logs := resetReactionTestState(t)
	api := newFakeTelegramAPI(t, http.StatusInternalServerError)
	bot := newReactionTestBot(t, api.server.URL)
	bc := newReactionTestController(bot)

	if err := bc.handleUsageCommand(usageUpdateContext(bot, 701, 31)); err != nil {
		t.Fatalf("first /usage error: %v", err)
	}
	waitForReactionJobs(t)
	if sends, reactions := api.counts(); sends != 1 || reactions != 1 {
		t.Fatalf("500 reaction calls = sends:%d reactions:%d, want 1/1", sends, reactions)
	}
	if !strings.Contains(logs.String(), "telegram reaction") || !strings.Contains(logs.String(), "500") {
		t.Fatalf("500 reaction log = %q, want real failure", logs.String())
	}
	if strings.Contains(strings.ToUpper(logs.String()), "REACTION_INVALID") {
		t.Fatalf("500 reaction misclassified as REACTION_INVALID: %q", logs.String())
	}

	if err := bc.handleUsageCommand(usageUpdateContext(bot, 701, 32)); err != nil {
		t.Fatalf("second /usage error: %v", err)
	}
	waitForReactionJobs(t)
	if sends, reactions := api.counts(); sends != 2 || reactions != 2 {
		t.Fatalf("second 500 calls = sends:%d reactions:%d, want 2/2 (no suppression, no loop)", sends, reactions)
	}
}

func TestReactionRedaction(t *testing.T) {
	logs := resetReactionTestState(t)

	deadlineErr := sanitizeReactionError("test-token", &url.Error{
		Op:  "Post",
		URL: "https://api.telegram.org/bottest-token/setMessageReaction",
		Err: context.DeadlineExceeded,
	})
	if !errors.Is(deadlineErr, context.DeadlineExceeded) {
		t.Fatalf("deadline sanitized error = %v, want errors.Is(context.DeadlineExceeded)", deadlineErr)
	}
	if strings.Contains(deadlineErr.Error(), "test-token") || strings.Contains(deadlineErr.Error(), "https://api.telegram.org") {
		t.Fatalf("deadline error leaked token or URL: %v", deadlineErr)
	}
	canceledErr := sanitizeReactionError("test-token", &url.Error{
		Op:  "Post",
		URL: "https://api.telegram.org/bottest-token/setMessageReaction",
		Err: context.Canceled,
	})
	if !errors.Is(canceledErr, context.Canceled) {
		t.Fatalf("canceled sanitized error = %v, want errors.Is(context.Canceled)", canceledErr)
	}
	if strings.Contains(canceledErr.Error(), "test-token") {
		t.Fatalf("canceled error leaked token: %v", canceledErr)
	}
	rawErr := sanitizeReactionError("test-token", errors.New("dial failed for https://api.telegram.org/bottest-token/setMessageReaction"))
	if rawErr == nil || strings.Contains(rawErr.Error(), "test-token") {
		t.Fatalf("raw sanitized error leaked token: %v", rawErr)
	}

	api := newFakeTelegramAPI(t, http.StatusOK)
	api.dropReaction = true
	bot := newReactionTestBot(t, api.server.URL)
	bc := newReactionTestController(bot)
	if err := bc.handleUsageCommand(usageUpdateContext(bot, 801, 41)); err != nil {
		t.Fatalf("network failure /usage error: %v", err)
	}
	waitForReactionJobs(t)
	if sends, reactions := api.counts(); sends != 1 || reactions != 1 {
		t.Fatalf("network reaction calls = sends:%d reactions:%d, want 1/1", sends, reactions)
	}
	if strings.Contains(logs.String(), "test-token") {
		t.Fatalf("network reaction log leaked token: %q", logs.String())
	}
	if !strings.Contains(logs.String(), "telegram reaction") {
		t.Fatalf("network reaction log = %q, want real failure", logs.String())
	}
}
