package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/observability"
	"github.com/igormaneschy/aurelia/internal/session"
)

// User-visible lifecycle messages. These must avoid technical terms like
// "compactação", "calls", "ferramentas" per Long Flow UX v2 spec.
const (
	lifecycleCompactMessage       = "🧠 Preparando o contexto da conversa antes de continuar..."
	lifecycleCompactFailedMessage = "⚠️ Preparação do contexto não concluída. Retomando sessão com segurança."
	lifecycleRotateMessage        = "🔄 Preparando uma retomada segura da conversa..."
	lifecycleRotateSuccessMessage = "✅ Contexto preparado. Continuando com segurança."
	lifecycleRotateFailedMessage  = "⚠️ Preparação do contexto não concluída. Retomando sessão com segurança."
)

// lifecycleDecisionResult captures the outcome of a lifecycle evaluation
// and any modifications to apply to the engine request.
type lifecycleDecisionResult struct {
	Decision      session.Decision
	ModifiedReq   *bridge.Request // non-nil when the request was modified
	SkipExecution bool            // true when the query should not proceed (critical failure)
	OwnerLost     bool            // true when the active run was superseded before lifecycle
	ErrorMessage  string          // user-facing message when SkipExecution
}

// lifecycleStatsTelemetry captures the bounded outcome of the per-turn
// get-session-stats call. ErrClass is an allowlist value, never raw SDK text.
type lifecycleStatsTelemetry struct {
	Attempted  bool
	OK         bool
	DurationMs int
	ErrClass   string
}

func (s *Service) sendLifecycleNotice(chatID int64, threadID int, userID int64, kind, message string, owners ...runOwnership) {
	if s.output == nil {
		return
	}
	if _, err := s.output.SendText(chatID, threadID, message); err != nil {
		log.Printf("lifecycle: send notice failed chat=%d thread=%d: %s", chatID, threadID, sanitizeForPersistence(err.Error(), maxRunlogErrorRunes))
		return
	}
	s.recordLifecycleNotice(chatID, threadID, userID, kind, message, owners...)
}

// recordLifecycleNotice persists the sanitized text of a user-visible
// lifecycle/status message in the active runlog (AUR-045). Lifecycle events
// are outside the bounded bridge-telemetry budget, so the notice stays
// auditable even when compaction/tool telemetry is dropped.
func (s *Service) recordLifecycleNotice(chatID int64, threadID int, userID int64, kind, message string, owners ...runOwnership) {
	if s.runLog == nil || kind == "" {
		return
	}
	ev := observability.NewEvent("", observability.PhaseSessionLifecycle, fmt.Sprintf("notice=%s", kind))
	ev.MetadataJSON = telemetryMetadata(map[string]any{
		"kind": kind,
		"text": sanitizeForPersistence(message, maxRunlogErrorRunes),
	})
	s.recordPipelineEvent(chatID, threadID, userID, ev, firstRunOwnership(owners))
}

// applyLifecycle evaluates session health and applies the lifecycle decision
// to the engine request. It modifies req in-place when action is taken.
//
// Flow:
//  1. Gather signals from session store
//  2. Evaluate lifecycle against policy
//  3. Apply action:
//     - continue:   keep Continue=true (no change)
//     - cold_resume: force Continue=false
//     - compact:     explicit/manual fallback only
//     - rotate:      explicit/emergency fallback only; normal size management stays in PI
//  4. Record lifecycle decision as runlog event
//
// Returns a result with the modified request or skip signal.
func (s *Service) applyLifecycle(ctx context.Context, req *bridge.Request, chatID int64, threadID int, userID int64, owners ...runOwnership) lifecycleDecisionResult {
	ownership := firstRunOwnership(owners)
	if len(owners) > 0 && !s.runOwnershipActive(chatID, threadID, userID, owners) {
		return lifecycleDecisionResult{SkipExecution: true, OwnerLost: true}
	}
	if s.config == nil {
		dec := session.Decision{
			State:  session.HealthHealthy,
			Action: session.ActionContinue,
			Reason: "lifecycle unavailable: missing config",
		}
		s.recordLifecycleDecision(chatID, threadID, userID, dec, lifecycleStatsTelemetry{}, ownership)
		return lifecycleDecisionResult{Decision: dec}
	}

	// Get lifecycle policy from config
	lc := s.config.SessionLifecycle
	if !lc.Enabled {
		dec := session.Decision{
			State:  session.HealthHealthy,
			Action: session.ActionContinue,
			Reason: "lifecycle disabled",
		}
		s.recordLifecycleDecision(chatID, threadID, userID, dec, lifecycleStatsTelemetry{}, ownership)
		return lifecycleDecisionResult{Decision: dec}
	}

	policy := lc.LifecyclePolicy()

	// Gather health signals from session store (nil-safe for tests), then enrich
	// with PI stats when the bridge can inspect the persisted session file.
	var signals session.HealthSignals
	if s.sessions != nil {
		signals = s.sessions.GetHealthSignals(chatID, threadID, userID)
	}
	signals, statsInfo := s.enrichLifecycleSignals(ctx, req, signals)
	if len(owners) > 0 && !s.runOwnershipActive(chatID, threadID, userID, owners) {
		return lifecycleDecisionResult{SkipExecution: true, OwnerLost: true}
	}

	// Evaluate base lifecycle, then apply token guard for active large sessions.
	dec := session.EvaluateLifecycle(signals, policy)
	sessionKey := session.SessionKey{ChatID: chatID, ThreadID: threadID, UserID: userID}

	if dec.Action == session.ActionContinue && signals.Active && signals.ContextUsagePct > 0 {
		if warnPct := longSessionAttentionPct(policy); warnPct > 0 && signals.ContextUsagePct >= float64(warnPct) {
			s.maybeNudgeLongSession(chatID, threadID, userID, signals.ContextTokens, signals.ContextWindow, signals.ContextUsagePct, ownership)
		}
		if guardDec, escalated := s.tokenGuard.Evaluate(sessionKey, signals.ContextUsagePct, policy); escalated {
			dec = guardDec
			log.Printf("lifecycle: token guard escalation chat=%d thread=%d user=%d action=%s reason=%q",
				chatID, threadID, userID, dec.Action, dec.Reason)
		}
	}

	if dec.Action == session.ActionColdResume && s.tokenGuard != nil {
		s.tokenGuard.Reset(sessionKey)
	}

	log.Printf("lifecycle: chat=%d thread=%d user=%d state=%s action=%s reason=%q",
		chatID, threadID, userID, dec.State, dec.Action, dec.Reason)

	// Record lifecycle decision as runlog event
	s.recordLifecycleDecision(chatID, threadID, userID, dec, statsInfo, ownership)

	// Apply action
	switch dec.Action {
	case session.ActionContinue:
		// No change — buildBridgeRequest already sets Continue=true for active sessions
		return lifecycleDecisionResult{Decision: dec}

	case session.ActionColdResume:
		// Force Continue=false — session will be resumed without continuing
		req.Options.Continue = false
		return lifecycleDecisionResult{
			Decision:    dec,
			ModifiedReq: req,
		}

	case session.ActionCompact:
		// Notify user about context preparation (per Long Flow UX v2, avoid
		// technical compaction language in user-facing messages).
		s.sendLifecycleNotice(chatID, threadID, userID, "compact_start", lifecycleCompactMessage, ownership)

		result, err := s.compactSession(ctx, chatID, threadID, userID, req.Options, ownership)
		if err != nil {
			safeErr := sanitizeForPersistence(RedactSessionErrorText(err, req.Options.Resume), maxRunlogErrorRunes)
			log.Printf("lifecycle: compaction failed for chat=%d: %s — falling back to cold resume", chatID, safeErr)
			s.sendLifecycleNotice(chatID, threadID, userID, "compact_failed", lifecycleCompactFailedMessage, ownership)
			s.withRunOwnership(chatID, threadID, userID, owners, func() {
				if s.sessions != nil {
					s.sessions.MarkFailure(chatID, threadID, userID, "compaction failed")
				}
			})
			req.Options.Continue = false
			return lifecycleDecisionResult{
				Decision: session.Decision{
					State:  session.HealthSuspect,
					Action: session.ActionColdResume,
					Reason: "compaction failed",
				},
				ModifiedReq: req,
			}
		}

		if result == nil || !result.Success {
			log.Printf("lifecycle: compaction returned unsuccessful result for chat=%d", chatID)
			s.withRunOwnership(chatID, threadID, userID, owners, func() {
				if s.sessions != nil {
					s.sessions.MarkFailure(chatID, threadID, userID, "compaction returned unsuccessful result")
				}
			})
			req.Options.Continue = false
			return lifecycleDecisionResult{
				Decision: session.Decision{
					State:  session.HealthSuspect,
					Action: session.ActionColdResume,
					Reason: "compaction returned unsuccessful result",
				},
				ModifiedReq: req,
			}
		}

		log.Printf("lifecycle: compaction succeeded for chat=%d tokens_before=%d", chatID, result.TokensBefore)
		if s.tokenGuard != nil {
			s.tokenGuard.Reset(sessionKey)
		}

		// After compaction, the session is healthy enough to continue
		if result.SessionFile != "" {
			req.Options.Resume = result.SessionFile
		}
		req.Options.Continue = true
		return lifecycleDecisionResult{
			Decision:    dec,
			ModifiedReq: req,
		}

	case session.ActionRotate:
		// Rotation is triggered by the token guard when input tokens exceed
		// rotate_after or PI compaction fails to bound growth in time.
		// Notify user about session rotation (per Long Flow UX v2, avoid
		// technical terms and old lifecycle language in user-facing messages).
		s.sendLifecycleNotice(chatID, threadID, userID, "rotate_start", lifecycleRotateMessage, ownership)

		result, err := s.rotateSession(ctx, chatID, threadID, userID, req.Options)
		if err != nil {
			log.Printf("lifecycle: rotation failed for chat=%d: %s — falling back to cold resume", chatID, sanitizeForPersistence(RedactSessionErrorText(err, req.Options.Resume), maxRunlogErrorRunes))

			// Show billing-specific message if provider is out of credits.
			// Skip MarkFailure for billing errors — they're provider issues, not session failures.
			if isBillingError(err.Error()) {
				s.sendLifecycleNotice(chatID, threadID, userID, "provider_no_credits", "⚠️ Provider sem créditos. Troque com `/model`.", ownership)
			} else {
				s.sendLifecycleNotice(chatID, threadID, userID, "rotate_failed", lifecycleRotateFailedMessage, ownership)
				s.withRunOwnership(chatID, threadID, userID, owners, func() {
					if s.sessions != nil {
						s.sessions.MarkFailure(chatID, threadID, userID, "rotation failed")
					}
				})
			}
			req.Options.Continue = false
			return lifecycleDecisionResult{
				Decision: session.Decision{
					State:  session.HealthSuspect,
					Action: session.ActionColdResume,
					Reason: "rotation failed",
				},
				ModifiedReq: req,
			}
		}

		if result == nil || !result.Success || result.NewSessionFile == "" {
			log.Printf("lifecycle: rotation returned invalid result for chat=%d", chatID)
			s.withRunOwnership(chatID, threadID, userID, owners, func() {
				if s.sessions != nil {
					s.sessions.MarkFailure(chatID, threadID, userID, "rotation returned invalid result")
				}
			})
			req.Options.Continue = false
			return lifecycleDecisionResult{
				Decision: session.Decision{
					State:  session.HealthSuspect,
					Action: session.ActionColdResume,
					Reason: "rotation returned invalid result",
				},
				ModifiedReq: req,
			}
		}

		log.Printf("lifecycle: rotation succeeded for chat=%d old=%s new=%s",
			chatID, filepath.Base(result.OldSessionFile), filepath.Base(result.NewSessionFile))
		if s.tokenGuard != nil {
			s.tokenGuard.Reset(sessionKey)
		}

		s.sendLifecycleNotice(chatID, threadID, userID, "rotate_success", lifecycleRotateSuccessMessage, ownership)

		// Update session store with new session file. SetSession already marks
		// active=true, and we continue from the compacted session instead of
		// forcing a cold resume that injects checkpoint data unnecessarily.
		s.withRunOwnership(chatID, threadID, userID, owners, func() {
			if s.sessions != nil {
				s.sessions.SetSession(chatID, threadID, userID, result.NewSessionFile)
				s.sessions.ClearFailureState(chatID, threadID, userID)
			}
		})

		req.Options.Resume = result.NewSessionFile
		// Validate the new session file exists before setting Continue=true.
		// A missing/corrupt file with Continue=true would cause the PI SDK
		// to fail silently. Fall back to cold resume in that case.
		if fi, err := os.Stat(result.NewSessionFile); err == nil && fi.Size() > 0 {
			req.Options.Continue = true
		} else {
			log.Printf("lifecycle: rotated session file missing or empty (%s), falling back to cold resume", filepath.Base(result.NewSessionFile))
			req.Options.Continue = false
		}
		return lifecycleDecisionResult{
			Decision:    dec,
			ModifiedReq: req,
		}
	}

	return lifecycleDecisionResult{Decision: dec}
}

// enrichLifecycleSignals reads PI session stats when possible and merges them
// into store-derived signals. Stats failures are non-fatal: lifecycle still
// protects known cold/suspect sessions from the store metadata. The returned
// telemetry is bounded (bools, milliseconds, error class) and never carries
// raw SDK/provider text.
func (s *Service) enrichLifecycleSignals(ctx context.Context, req *bridge.Request, signals session.HealthSignals) (session.HealthSignals, lifecycleStatsTelemetry) {
	if s == nil || req == nil || req.Options.Resume == "" {
		return signals, lifecycleStatsTelemetry{}
	}
	if s.testSessionStats == nil && s.bridge == nil {
		return signals, lifecycleStatsTelemetry{}
	}

	started := time.Now()
	statsCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	var stats *bridge.SessionStats
	var err error
	if s.testSessionStats != nil {
		stats, err = s.testSessionStats(statsCtx, req.Options)
	} else {
		stats, err = s.bridge.GetSessionStats(statsCtx, req.Options)
	}
	elapsedMs := int(time.Since(started).Milliseconds())
	if elapsedMs < 0 {
		elapsedMs = 0
	}
	if err != nil {
		log.Printf("lifecycle: get-session-stats failed for session=%s: %s", filepath.Base(req.Options.Resume), sanitizeForPersistence(RedactSessionErrorText(err, req.Options.Resume), maxRunlogErrorRunes))
		return signals, lifecycleStatsTelemetry{
			Attempted:  true,
			OK:         false,
			DurationMs: elapsedMs,
			ErrClass:   classifyLifecycleStatsError(err),
		}
	}
	if stats == nil {
		return signals, lifecycleStatsTelemetry{
			Attempted:  true,
			OK:         false,
			DurationMs: elapsedMs,
			ErrClass:   "nil",
		}
	}

	signals.InputTokens = stats.InputTokens
	signals.OutputTokens = stats.OutputTokens
	signals.TotalMessages = stats.TotalMessages
	signals.AssistantMessages = stats.AssistantMessages
	signals.ToolResults = stats.ToolResults
	// Current context relative to the model window — the metric that drives
	// context decisions (not the cumulative billing tokens above).
	signals.ContextUsagePct = stats.ContextUsagePct
	signals.ContextTokens = stats.ContextTokens
	signals.ContextWindow = stats.ContextWindow
	return signals, lifecycleStatsTelemetry{
		Attempted:  true,
		OK:         true,
		DurationMs: elapsedMs,
	}
}

// classifyLifecycleStatsError maps a stats failure to the bounded allowlist
// persisted in the runlog. Raw error text never leaves the journal.
func classifyLifecycleStatsError(err error) string {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "timeout"
	}
	if bridge.SessionStatsKindOf(err) == bridge.SessionStatsMissing {
		return "session_missing"
	}
	return "bridge_error"
}

// rotateSession runs the rotate-session bridge command with a timeout.
func (s *Service) rotateSession(ctx context.Context, chatID int64, threadID int, userID int64, opts bridge.RequestOptions) (*bridge.RotateSessionResult, error) {
	if s.testRotateSession != nil {
		return s.testRotateSession(ctx, chatID, threadID, userID, opts)
	}
	if s.bridge == nil {
		return nil, fmt.Errorf("bridge not available")
	}

	rotateCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	// Ensure resume path is set
	if opts.Resume == "" && s.sessions != nil {
		opts.Resume = s.sessions.GetSession(chatID, threadID, userID)
	}
	opts.ChatID = chatID
	opts.ThreadID = threadID
	opts.UserID = userID

	return s.bridge.RotateSession(rotateCtx, opts)
}

// compactSession runs the compact-session bridge command with a timeout and
// records bounded compaction telemetry in the active runlog. The runlog must
// already be started (processRunWithCancel starts it before applyLifecycle)
// so proactive compaction events share the same run_id/request_id as the
// prompt that follows. If the runlog state is missing (Start failed), the
// call stays fail-open: compaction still runs, its events are just not
// persisted.
func (s *Service) compactSession(ctx context.Context, chatID int64, threadID int, userID int64, opts bridge.RequestOptions, owners ...runOwnership) (*bridge.CompactSessionResult, error) {
	ownership := firstRunOwnership(owners)
	if s.testCompactSession != nil {
		// Test hook: mirror the event-aware bridge path by recording a
		// bounded start before and end after the hook call.
		s.recordCompactionEvent(chatID, threadID, userID, bridge.CompactSessionEvent{
			Type: "compaction_start", Reason: "manual",
		}, ownership)
		result, err := s.testCompactSession(ctx, chatID, threadID, userID, opts)
		end := bridge.CompactSessionEvent{
			Type: "compaction_end", Reason: "manual",
			Success: result != nil && result.Success,
		}
		if err != nil || result == nil || !result.Success {
			end.ErrorClass = "compaction_error"
		}
		if result != nil && result.TokensBefore > 0 {
			end.TokensBefore = result.TokensBefore
		}
		s.recordCompactionEvent(chatID, threadID, userID, end, ownership)
		return result, err
	}
	if s.bridge == nil {
		return nil, fmt.Errorf("bridge not available")
	}

	compactCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	// Ensure resume path is set
	if opts.Resume == "" && s.sessions != nil {
		opts.Resume = s.sessions.GetSession(chatID, threadID, userID)
	}
	opts.ChatID = chatID
	opts.ThreadID = threadID
	opts.UserID = userID

	// Stream bounded intermediate compaction events into the runlog timeline.
	// The callback only receives enum/static fields (never raw SDK text) and
	// runs on the caller's goroutine, so no extra synchronization is needed.
	sawStart := false
	sawEnd := false
	onEvent := func(ev bridge.CompactSessionEvent) {
		if ev.Type == "compaction_start" {
			sawStart = true
		}
		if ev.Type == "compaction_end" {
			sawEnd = true
		}
		s.recordCompactionEvent(chatID, threadID, userID, ev, ownership)
	}
	result, err := s.bridge.CompactSessionWithEvents(compactCtx, opts, onEvent)
	if err != nil && sawStart && !sawEnd {
		// The bridge stream failed without emitting a compaction_end: record
		// a bounded failure classification so the timeline shows the outcome
		// (the raw error message is never persisted).
		s.recordCompactionEvent(chatID, threadID, userID, bridge.CompactSessionEvent{
			Type:       "compaction_end",
			Reason:     "manual",
			Success:    false,
			ErrorClass: "compaction_error",
		}, ownership)
	}
	if err == nil && result != nil && sawStart && !sawEnd {
		// A successful bridge result without a streamed terminal event must not
		// look like an unobserved success in the runlog.
		s.recordCompactionEvent(chatID, threadID, userID, bridge.CompactSessionEvent{
			Type:         "compaction_end",
			Reason:       "manual",
			Success:      result.Success,
			TokensBefore: result.TokensBefore,
		}, ownership)
	}
	return result, err
}

// recordCompactionEvent persists a single bounded compaction event into the
// active runlog timeline (best-effort). Only enum/static values are written:
// reason is normalized to manual|automatic|unknown, error_class to the
// compaction_error allowlist (anything else degrades to "unknown"), and the
// raw SDK reason/error text never reaches the timeline.
func (s *Service) recordCompactionEvent(chatID int64, threadID int, userID int64, ev bridge.CompactSessionEvent, owners ...runOwnership) {
	if s.runLog == nil {
		return
	}
	if ev.Type != "compaction_start" && ev.Type != "compaction_end" {
		return
	}
	meta := map[string]any{"event": ev.Type, "source": "bridge_health"}
	if requestID := safeTelemetryID(ev.RequestID); requestID != "" {
		meta["request_id"] = requestID
	}
	if ts := safeTelemetryTimestamp(ev.Timestamp); ts != "" {
		meta["ts_iso"] = ts
	}
	meta["reason"] = normalizeCompactionReason(ev.Reason)
	if ev.Type == "compaction_end" {
		meta["success"] = ev.Success
		if ev.ErrorClass != "" {
			meta["error_class"] = normalizeErrorClass(ev.ErrorClass)
		}
		meta["tokens_before"] = boundedTelemetryMetric(ev.TokensBefore, false)
		// Explicit pointer presence: 0 (neutral) and negative (effective
		// reduction) deltas are observable, never hidden.
		if ev.TokensAfter != nil {
			meta["tokens_after"] = boundedTelemetryMetric(*ev.TokensAfter, false)
		}
		if ev.DeltaTokens != nil {
			delta := boundedTelemetryMetric(*ev.DeltaTokens, true)
			meta["delta_tokens"] = delta
			meta["effectiveness"] = compactionEffectiveness(delta)
		} else {
			meta["effectiveness"] = "unknown"
		}
		if ev.DurationMeasured && ev.DurationMs >= 0 && ev.DurationMs <= 24*time.Hour.Milliseconds() {
			meta["duration_measured"] = true
			meta["duration_ms"] = ev.DurationMs
		}
	}
	evRun := observability.NewEvent("",
		observability.PhaseBridgeCompaction, fmt.Sprintf("event=%s", ev.Type))
	evRun.MetadataJSON = telemetryMetadata(meta)
	s.recordPipelineEvent(chatID, threadID, userID, evRun, firstRunOwnership(owners))
}

// recordLifecycleDecision records the lifecycle decision as a runlog event,
// together with the bounded outcome of the per-turn stats call (AUR-005).
func (s *Service) recordLifecycleDecision(chatID int64, threadID int, userID int64, dec session.Decision, stats lifecycleStatsTelemetry, owners ...runOwnership) {
	if s.runLog == nil {
		return
	}
	ev := observability.NewEvent("",
		observability.PhaseSessionLifecycle,
		fmt.Sprintf("state=%s action=%s reason=%s", dec.State, dec.Action, sanitizeForPersistence(dec.Reason, maxRunlogErrorRunes)))
	meta := map[string]any{"stats_attempted": stats.Attempted}
	if stats.Attempted {
		meta["stats_ok"] = stats.OK
		meta["stats_ms"] = boundedTelemetryMetric(stats.DurationMs, false)
		if stats.ErrClass != "" {
			meta["stats_err"] = stats.ErrClass
		}
	}
	ev.MetadataJSON = telemetryMetadata(meta)
	s.recordPipelineEvent(chatID, threadID, userID, ev, firstRunOwnership(owners))
}

// getLifecyclePolicy returns the active lifecycle policy from config.
func (s *Service) getLifecyclePolicy() session.LifecyclePolicy {
	if s.config == nil {
		return session.DefaultLifecyclePolicy()
	}
	return s.config.SessionLifecycle.LifecyclePolicy()
}

// formatTokenCount renders a token count compactly (121000 -> "121k").
func formatTokenCount(n int64) string {
	if n < 0 {
		n = 0
	}
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.0fk", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// longSessionAttentionPct returns the context-usage percentage at which the
// one-shot long-session nudge fires (percentage of the model's context window).
// Returns 0 when disabled.
func longSessionAttentionPct(policy session.LifecyclePolicy) int {
	return policy.WarnContextPct
}

// maybeNudgeLongSession tells the user once per session that the conversation
// is getting long, offering /new as a clean start. It never compacts or rotates
// — the decision stays with the user and TokenGuard remains the only emergency
// fallback. The nudge is claimed atomically in the session store, so concurrent
// runs cannot duplicate it.
func (s *Service) maybeNudgeLongSession(chatID int64, threadID int, userID int64, contextTokens, contextWindow int, contextPct float64, owners ...runOwnership) {
	if s == nil || s.sessions == nil || s.output == nil {
		return
	}
	// Claim first to keep exactly-once under concurrency, but only a
	// successful delivery consumes it: on SendText failure release the claim
	// so the one-shot nudge can be redelivered later (AUR-010).
	claim, claimed := s.sessions.ClaimLongSessionNudge(chatID, threadID, userID)
	if !claimed {
		return
	}
	usage := fmt.Sprintf("%.0f%% da janela", contextPct)
	if contextTokens > 0 && contextWindow > 0 {
		usage = fmt.Sprintf("%s / %s tokens, %.0f%% da janela", formatTokenCount(int64(contextTokens)), formatTokenCount(int64(contextWindow)), contextPct)
	}
	msg := fmt.Sprintf("📈 Esta conversa está longa (%s). Posso seguir normalmente; se quiser um começo limpo, use /new (o histórico da conversa fica salvo).", usage)
	if _, err := s.output.SendText(chatID, threadID, msg); err != nil {
		log.Printf("pipeline: SendText(long-session nudge) failed for chat=%d: %s", chatID, sanitizeForPersistence(err.Error(), maxRunlogErrorRunes))
		s.sessions.ReleaseLongSessionNudge(chatID, threadID, userID, claim)
		return
	}
	s.recordLifecycleNotice(chatID, threadID, userID, "long_session_nudge", msg, owners...)
}

// EvaluatePendingNudgesAtStartup evaluates long-session nudge eligibility once
// at daemon boot / cold-restart session restore, after the session store has
// loaded (AUR-010). Exactly-once is shared with the per-turn path via the
// atomic claim, so no duplicate is fired. Requires warnPct > 0; a session
// already nudged, not long enough, or without context stats is skipped.
func (s *Service) EvaluatePendingNudgesAtStartup(ctx context.Context) {
	if s == nil || s.sessions == nil || s.output == nil {
		return
	}
	if s.config != nil && !s.config.SessionLifecycle.Enabled {
		return
	}
	warnPct := longSessionAttentionPct(s.getLifecyclePolicy())
	if warnPct <= 0 {
		return
	}
	for _, info := range s.sessions.AllSessions() {
		signals := s.sessions.GetHealthSignals(info.ChatID, info.ThreadID, info.UserID)
		req := bridge.Request{Options: bridge.RequestOptions{
			ChatID:   info.ChatID,
			ThreadID: info.ThreadID,
			UserID:   info.UserID,
			Resume:   info.SessionFile,
		}}
		signals, _ = s.enrichLifecycleSignals(ctx, &req, signals)
		if signals.ContextUsagePct <= 0 || signals.ContextUsagePct < float64(warnPct) {
			continue
		}
		s.maybeNudgeLongSession(info.ChatID, info.ThreadID, info.UserID, signals.ContextTokens, signals.ContextWindow, signals.ContextUsagePct)
	}
}

// getIdleTimeout returns the configured idle timeout, falling back to defaultIdleTimeout
// when config is not available or lifecycle is disabled.
func (s *Service) getIdleTimeout() time.Duration {
	if s.config == nil || !s.config.SessionLifecycle.Enabled {
		return defaultIdleTimeout
	}
	min := s.config.SessionLifecycle.IdleTimeoutMinutes
	if min <= 0 {
		return defaultIdleTimeout
	}
	return time.Duration(min) * time.Minute
}
