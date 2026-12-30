package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/igormaneschy/aurelia/internal/agents"
	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/config"
	"github.com/igormaneschy/aurelia/internal/memorycontext"
	"github.com/igormaneschy/aurelia/internal/observability"
	"github.com/igormaneschy/aurelia/internal/persona"
	"github.com/igormaneschy/aurelia/internal/profiles"
	"github.com/igormaneschy/aurelia/internal/projectbinding"
	"github.com/igormaneschy/aurelia/internal/runlog"
	"github.com/igormaneschy/aurelia/internal/runtime"
	"github.com/igormaneschy/aurelia/internal/security"
	"github.com/igormaneschy/aurelia/internal/session"
	"github.com/igormaneschy/aurelia/internal/transport"
	"github.com/igormaneschy/aurelia/internal/users"
)

// ProgressState is a surface-neutral progress state. The core emits states;
// each transport (Telegram receipt, TUI indicator) maps them to its own
// surface without duplicating messages or polluting the transcript.
type ProgressState string

const (
	// ProgressStateWorking means the run is actively producing feedback
	// (tool_use, assistant text, steer resume).
	ProgressStateWorking ProgressState = "working"
	// ProgressStateWaiting means no feedback within the heartbeat threshold;
	// the model is thinking without tools.
	ProgressStateWaiting ProgressState = "waiting"
	// ProgressStateStallWarning means the bridge reported a stall with
	// severity=warning (long silence).
	ProgressStateStallWarning ProgressState = "stall_warning"
	// ProgressStateStallUrgent means the bridge reported a stall with
	// severity=urgent.
	ProgressStateStallUrgent ProgressState = "stall_urgent"
	// ProgressStateToolRunning means a tool is executing: the silence belongs
	// to the tool, not the model. The detail carries the safe tool label and
	// the elapsed time.
	ProgressStateToolRunning ProgressState = "tool_running"
	// ProgressStateToolSlow means a single tool has been executing beyond the
	// slow-warning threshold. Honest long-command notice — never the
	// "model struggling" copy.
	ProgressStateToolSlow ProgressState = "tool_slow"
	// ProgressStateProviderWait means the provider has not returned the first
	// chunk of the current turn yet: the prompt is being prefilled (a large
	// context on a slow/local model dominates latency). The silence belongs to
	// the provider, so this is progress — never stall/steer copy.
	ProgressStateProviderWait ProgressState = "provider_wait"
	// ProgressStateDone means the run completed with a result.
	ProgressStateDone ProgressState = "done"
	// ProgressStateCanceled means the run was canceled before completion.
	ProgressStateCanceled ProgressState = "canceled"
	// ProgressStateFailed means the run ended with an error.
	ProgressStateFailed ProgressState = "failed"
)

// ProgressReporter reports bridge tool activity to the chat transport.
type ProgressReporter interface {
	ReportTool(toolName, detail string)
	ReportToolResult(summary string)
	ReportText(text string)
	// ReportState carries a surface-neutral state change with an optional
	// human detail string. Adapters render it in their own surface.
	ReportState(state ProgressState, detail string)
	Delete()
}

// Output adapts pipeline responses to a chat transport such as Telegram.
type Output interface {
	StartTyping(chatID int64, threadID int) func()
	NewProgress(chatID int64, threadID int) ProgressReporter
	SendError(chatID int64, threadID int, text string) error
	SendReply(chatID int64, threadID int, text string) (int64, error)
	SendText(chatID int64, threadID int, text string) (transport.MessageHandle, error)
	DeleteMessage(message transport.MessageHandle)
	ConfirmMessage(chatID int64, messageID int)
}

// Config contains dependencies needed by the business pipeline.
type Config struct {
	AppConfig      *config.AppConfig
	Bridge         *bridge.Bridge
	Agents         *agents.Registry
	Profiles       *profiles.Resolver // Phase 1: canonical profile resolver
	Persona        *persona.CanonicalIdentityService
	Sessions       *session.Store
	Resolver       *runtime.PathResolver
	ExePath        string
	BotCwd         string
	Output         Output
	ProjectIndex   *runtime.ProjectIndex
	Bindings       projectbinding.Store
	RunLog         runlog.Store
	MemoryProvider memorycontext.Provider
	UsersStore     *users.Store
	UserResolver   *users.Resolver
	// TokenGuard, when set, is shared across pipeline instances so the TUI
	// (which creates a pipeline per send) retains stall-turn compaction state.
	// When nil, NewService creates a fresh one.
	TokenGuard *session.TokenGuard
	// EntryPoint identifies the surface that triggered this pipeline instance.
	// Accepted values from observability: "telegram" (default), "tui", "cron".
	// When empty, NewService normalizes to observability.EntryPointTelegram.
	EntryPoint string
	// RunID optionally links this pipeline instance to a caller-owned run id.
	// Empty means startRunLog generates a new id.
	RunID string
	// OnTurnComplete, when set, is called once after a successful turn is
	// delivered. It must be best-effort and not block; turnCorrelation is opaque.
	OnTurnComplete func(chatID int64, threadID int, userID int64, isPrivateChat bool, turnCorrelation string)
}

// Service owns the LLM/message pipeline independent from Telegram routing.
type Service struct {
	config            *config.AppConfig
	runID             string
	bridge            *bridge.Bridge // PI-specific: lifecycle, cancel, model catalog
	queryMaxRetries   int
	queryRetryBackoff time.Duration
	fallbackProvider  string
	fallbackModel     string
	openRouterAPIKey  string
	// OnEvent is called when executeQuery emits an observable event (retry, fallback).
	// The callback must be fast and fail-open. May be nil.
	OnEvent func(chatID int64, threadID int, userID int64, phase, level, message string)
	// timerFactory injects the run-cap and warning clock in tests; nil uses time.NewTimer.
	timerFactory func(d time.Duration) (<-chan time.Time, func() bool)
	// testBridgeQuery overrides the run's bridge call in tests when set.
	testBridgeQuery    func(ctx context.Context, req bridge.Request) (<-chan bridge.Event, error)
	testSessionStats   func(ctx context.Context, opts bridge.RequestOptions) (*bridge.SessionStats, error)
	testCompactSession func(ctx context.Context, chatID int64, threadID int, userID int64, opts bridge.RequestOptions) (*bridge.CompactSessionResult, error)
	testRotateSession  func(ctx context.Context, chatID int64, threadID int, userID int64, opts bridge.RequestOptions) (*bridge.RotateSessionResult, error)
	// testBridgeExecuteSync overrides bridge.ExecuteSync in tests when set
	// (follow-up/abort/get-state synchronous commands).
	testBridgeExecuteSync func(ctx context.Context, req bridge.Request) (*bridge.Event, error)
	agents                *agents.Registry
	profiles              *profiles.Resolver // Phase 1: canonical profile resolver
	persona               *persona.CanonicalIdentityService
	sessions              *session.Store
	resolver              *runtime.PathResolver
	exePath               string
	botCwd                string
	output                Output
	projectIndex          *runtime.ProjectIndex
	bindings              projectbinding.Store
	bridgeFailures        FailureTracker
	activeSessions        sync.Map // "chatID:threadID:userID" → context.CancelFunc
	runLog                runlog.Store
	runLogMu              sync.Mutex
	runLogStates          map[string]*runLogState
	memoryProvider        memorycontext.Provider
	onTurnComplete        func(chatID int64, threadID int, userID int64, isPrivateChat bool, turnCorrelation string)
	tokenGuard            *session.TokenGuard
	usersStore            *users.Store
	userResolver          *users.Resolver
	entryPoint            string
	// active tool monitoring state — set/cleared per-run for /status.
	toolStateMu      sync.Mutex
	activeToolStates map[string]activeToolState

	// modelCataloger checks model capability (SupportsImages) via the PI model
	// registry. Defaults to bridgeModelCataloger; overridden in tests.
	modelCataloger ModelCataloger
}

type activeToolState struct {
	tracker  *toolCallTracker
	detector *loopDetector
}

// NewService builds a pipeline service with explicit dependencies.
func NewService(cfg Config) *Service {
	s := &Service{
		config:           cfg.AppConfig,
		runID:            cfg.RunID,
		bridge:           cfg.Bridge,
		entryPoint:       normalizeEntryPoint(cfg.EntryPoint),
		agents:           cfg.Agents,
		profiles:         cfg.Profiles,
		persona:          cfg.Persona,
		sessions:         cfg.Sessions,
		resolver:         cfg.Resolver,
		exePath:          cfg.ExePath,
		botCwd:           cfg.BotCwd,
		output:           cfg.Output,
		projectIndex:     cfg.ProjectIndex,
		bindings:         cfg.Bindings,
		runLog:           cfg.RunLog,
		runLogStates:     make(map[string]*runLogState),
		memoryProvider:   cfg.MemoryProvider,
		onTurnComplete:   cfg.OnTurnComplete,
		tokenGuard:       cfg.TokenGuard,
		usersStore:       cfg.UsersStore,
		userResolver:     cfg.UserResolver,
		activeToolStates: make(map[string]activeToolState),
	}

	// Backward compat: create fresh instances when not injected by the caller.
	if s.tokenGuard == nil {
		s.tokenGuard = session.NewTokenGuard()
	}

	if cfg.Bridge != nil {
		s.modelCataloger = &bridgeModelCataloger{br: cfg.Bridge, ttl: defaultModelsCacheTTL}
		s.queryMaxRetries = defaultQueryMaxRetries
		s.queryRetryBackoff = defaultQueryRetryBackoff
		s.fallbackProvider = defaultFallbackProvider
		s.fallbackModel = defaultFallbackModel
		if cfg.AppConfig != nil {
			s.openRouterAPIKey = cfg.AppConfig.ProviderAPIKey("openrouter")
		}
		s.OnEvent = func(chatID int64, threadID int, userID int64, phase, level, message string) {
			s.recordPipelineEvent(chatID, threadID, userID, observability.RunEvent{
				Phase:   phase,
				Level:   level,
				Message: message,
			})
		}
	}

	return s
}

// normalizeEntryPoint normalizes the entry point string, defaulting to
// observability.EntryPointTelegram when empty or unknown.
func normalizeEntryPoint(ep string) string {
	if ep == "" {
		return observability.EntryPointTelegram
	}
	switch ep {
	case observability.EntryPointTelegram,
		observability.EntryPointTUI,
		observability.EntryPointCron,
		observability.EntryPointCLI:
		return ep
	default:
		return observability.EntryPointTelegram
	}
}

// EntryPoint returns the normalized entry point for this pipeline instance.
func (s *Service) EntryPoint() string {
	if s == nil {
		return ""
	}
	return s.entryPoint
}

// Cancel stops the active run for a chat thread by sending abort to bridge.
func (s *Service) Cancel(chatID int64, threadID int, userID ...int64) bool {
	if s == nil {
		return false
	}
	if s.bridge == nil {
		return false
	}
	uid := firstUserID(userID)
	key := sessionKey(chatID, threadID, uid)

	// Stop the old goroutine so it doesn't retry after abort.
	activeRunSlotMu.Lock()
	val, loaded := s.activeSessions.LoadAndDelete(key)
	abortTarget := ""
	if loaded {
		if oldRun, ok := val.(*activeRun); ok {
			markRunSuperseded(oldRun)
		}
		abortTarget = abortTargetForValue(val)
		if cancelFn := extractCancelFn(val); cancelFn != nil {
			cancelFn()
		}
	}
	activeRunSlotMu.Unlock()
	if !loaded {
		return false
	}
	if abortTarget == "" {
		return true
	}

	ctx, cancel := context.WithTimeout(context.Background(), bridgeCommandTimeout)
	defer cancel()
	_, err := s.executeSync(ctx, scopedAbortRequest(chatID, threadID, uid, abortTarget))
	return err == nil
}

// CancelAllForUser cancels all active sessions for a given user.
// Iterates the local activeSessions map and cancels each matching session.
// For each session found, it cancels the local goroutine context, removes
// the entry from activeSessions, and sends a scoped bridge abort with
// chatID, threadID, and userID.
//
// Returns true if at least one local active session was cancelled.
// Returns false if no active sessions matched or if s is nil.
func (s *Service) CancelAllForUser(userID int64) bool {
	if s == nil {
		return false
	}
	cancelled := false
	s.activeSessions.Range(func(key, value interface{}) bool {
		keyStr, ok := key.(string)
		if !ok {
			return true // skip non-string keys
		}
		chatID, threadID, uid, ok := parseSessionKey(keyStr)
		if !ok {
			log.Printf("pipeline: CancelAllForUser: skipping malformed key %q", keyStr)
			return true
		}
		if uid != userID {
			return true // belongs to a different user, leave it
		}

		// Cancel the local goroutine context and remove from active sessions.
		abortTarget := ""
		activeRunSlotMu.Lock()
		val, loaded := deleteActiveSessionForCancel(&s.activeSessions, keyStr, value)
		if loaded {
			if oldRun, ok := val.(*activeRun); ok {
				markRunSuperseded(oldRun)
			}
			abortTarget = abortTargetForValue(val)
			if cancelFn := extractCancelFn(val); cancelFn != nil {
				cancelFn()
				cancelled = true
			}
		}
		activeRunSlotMu.Unlock()

		// Send a targeted abort only for the run actually removed from the slot.
		if loaded && abortTarget != "" {
			s.sendScopedAbort(chatID, threadID, uid, abortTarget)
		}

		return true
	})
	return cancelled
}

// deleteActiveSessionForCancel removes the value observed by CancelAllForUser.
// A replacement may be installed between sync.Map.Range and the deletion; the
// activeRun path must compare the token so cancellation cannot delete the newer
// run. Legacy function values are not comparable in Go, so they retain the
// historical load-and-delete behavior under activeRunSlotMu.
func deleteActiveSessionForCancel(sessions *sync.Map, key string, expected any) (any, bool) {
	if run, ok := expected.(*activeRun); ok {
		if sessions.CompareAndDelete(key, run) {
			return run, true
		}
		return nil, false
	}
	return sessions.LoadAndDelete(key)
}

// scopedAbortRequest builds a targeted abort for the original query request ID.
func scopedAbortRequest(chatID int64, threadID int, userID int64, targetRequestID string) bridge.Request {
	return bridge.Request{
		Command:         "abort",
		TargetRequestID: targetRequestID,
		Options: bridge.RequestOptions{
			ChatID:   chatID,
			ThreadID: threadID,
			UserID:   userID,
		},
	}
}

// abortTargetForValue extracts the original query request ID from an active
// run. Legacy context.CancelFunc values have no target and return empty.
func abortTargetForValue(v any) string {
	run, ok := v.(*activeRun)
	if !ok || run == nil {
		return ""
	}
	run.mu.RLock()
	defer run.mu.RUnlock()
	return run.requestID
}

// setActiveRunRequestID updates the cancellation target after retries publish a
// fresh bridge request ID, but only while owner still holds the chat slot.
func (s *Service) setActiveRunRequestID(chatID int64, threadID int, userID int64, owner *activeRun, requestID string) bool {
	if owner == nil || requestID == "" {
		return false
	}
	activeRunSlotMu.Lock()
	defer activeRunSlotMu.Unlock()
	owner.mu.Lock()
	defer owner.mu.Unlock()
	if owner.superseded || owner.finalized {
		return false
	}
	current, ok := s.activeSessions.Load(sessionKey(chatID, threadID, userID))
	if !ok || current != owner {
		return false
	}
	owner.requestID = requestID
	return true
}

// sendScopedAbort sends a targeted abort; without a known target it refuses to
// fall back to a chat-wide abort.
func (s *Service) sendScopedAbort(chatID int64, threadID int, userID int64, targetRequestID string) {
	if s.bridge == nil || targetRequestID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), bridgeCommandTimeout)
	defer cancel()
	if _, err := s.executeSync(ctx, scopedAbortRequest(chatID, threadID, userID, targetRequestID)); err != nil {
		log.Printf("pipeline: abort failed for chat=%d: %s", chatID, sanitizeForPersistence(err.Error(), maxRunlogErrorRunes))
	}
}

// WorkStatus returns the active session status from the bridge.
// Returns a description string and the pending message count.
func (s *Service) WorkStatus(chatID int64, threadID int, userID ...int64) (string, int) {
	if s == nil {
		return "", 0
	}
	if s.bridge == nil {
		return "", 0
	}
	uid := firstUserID(userID)
	key := sessionKey(chatID, threadID, uid)
	if _, active := s.activeSessions.Load(key); !active {
		return "", 0
	}

	ctx, cancel := context.WithTimeout(context.Background(), bridgeCommandTimeout)
	defer cancel()
	ev, err := s.bridge.ExecuteSync(ctx, bridge.Request{
		Command: "get-state",
		Options: bridge.RequestOptions{
			ChatID:   chatID,
			ThreadID: threadID,
			UserID:   uid,
		},
	})
	if err != nil || ev == nil {
		return "", 0
	}

	var state struct {
		IsStreaming  bool `json:"is_streaming"`
		PendingCount int  `json:"pending_count"`
	}
	if err := json.Unmarshal([]byte(ev.Content), &state); err != nil {
		return "", 0
	}

	desc := "rodando"
	if !state.IsStreaming {
		desc = "processando"
	}
	return desc, state.PendingCount
}

// SetProjectIndex injects a cached project name index for fast lookup.
func (s *Service) SetProjectIndex(pi *runtime.ProjectIndex) {
	s.projectIndex = pi
}

// SetRunLog injects the run log store after construction (optional).
func (s *Service) SetRunLog(rl runlog.Store) {
	s.runLog = rl
}

// SetMemoryProvider swaps the ai-memory working-set provider after construction.
func (s *Service) SetMemoryProvider(provider memorycontext.Provider) {
	s.memoryProvider = provider
}

// TokenGuard returns the session token guard. Exposed so callers can share one
// instance across Telegram and TUI pipeline instances.
func (s *Service) TokenGuard() *session.TokenGuard {
	return s.tokenGuard
}

// getSecurityConfig returns the security configuration from AppConfig,
// falling back to safe defaults if not configured.
func (s *Service) getSecurityConfig() security.SecurityConfig {
	if s.config != nil {
		return s.config.SecurityConfig
	}
	return security.DefaultConfig()
}

// sessionKey builds a user-scoped key for the activeSessions map.
func sessionKey(chatID int64, threadID int, userID int64) string {
	return fmt.Sprintf("%d:%d:%d", chatID, threadID, userID)
}

// parseSessionKey parses a "chatID:threadID:userID" key into its components.
// Returns false if the key is malformed, has extra trailing content,
// or contains non-numeric fields.
func parseSessionKey(key string) (chatID int64, threadID int, userID int64, ok bool) {
	parts := strings.Split(key, ":")
	if len(parts) != 3 {
		return 0, 0, 0, false
	}
	cid, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, 0, 0, false
	}
	tid, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0, 0, 0, false
	}
	uid, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		return 0, 0, 0, false
	}
	return cid, tid, uid, true
}

func firstUserID(userID []int64) int64 {
	if len(userID) == 0 {
		return 0
	}
	return userID[0]
}

// ActiveToolSnapshot holds a point-in-time view of the active run's tool state
// for diagnostic display (e.g. /status). All fields are zero when no run is active.
type ActiveToolSnapshot struct {
	ToolCount   int
	LoopWarned  bool
	RecentTools []string // up to 5 most recent distinct tool names, oldest first
}

// SetActiveToolState records the active run's tool monitoring state.
// Called at the start of executeAsync; cleared on return.
func (s *Service) SetActiveToolState(chatID int64, threadID int, userID int64, tracker *toolCallTracker, detector *loopDetector) {
	s.toolStateMu.Lock()
	defer s.toolStateMu.Unlock()
	if s.activeToolStates == nil {
		s.activeToolStates = make(map[string]activeToolState)
	}
	s.activeToolStates[sessionKey(chatID, threadID, userID)] = activeToolState{tracker: tracker, detector: detector}
}

// ClearActiveToolState removes the active run's tool monitoring state.
func (s *Service) ClearActiveToolState(chatID int64, threadID int, userID int64) {
	s.toolStateMu.Lock()
	defer s.toolStateMu.Unlock()
	delete(s.activeToolStates, sessionKey(chatID, threadID, userID))
}

// GetActiveToolSnapshot returns a safe snapshot of the active run's tool state.
// Returns zero values when no run is active.
func (s *Service) GetActiveToolSnapshot(chatID int64, threadID int, userID int64) ActiveToolSnapshot {
	s.toolStateMu.Lock()
	state := s.activeToolStates[sessionKey(chatID, threadID, userID)]
	s.toolStateMu.Unlock()

	var snap ActiveToolSnapshot
	if state.tracker != nil {
		snap.ToolCount = state.tracker.countLocked()
	}
	if state.detector != nil {
		state.detector.mu.Lock()
		snap.LoopWarned = state.detector.warned
		snap.RecentTools = state.detector.recentDistinctToolsLocked(5)
		state.detector.mu.Unlock()
	}
	return snap
}

const bridgeCommandTimeout = 10 * time.Second
