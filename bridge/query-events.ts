// bridge/query-events.ts — query event pipeline (task 2.3 of
// openspec/changes/bridge-responsibility-split): single owner of the SDK
// event subscription, OutEvent translation, tool/compaction telemetry,
// provider-wait tracking and the health/stall monitor. Extracted verbatim
// from handleQuery (base 4bbe4e3 + 1.1/1.2); orchestrated by query.ts
// (task 2.4). No runtime imports from index.ts, no registries: shared state
// arrives via QueryEventContext, read per event/tick (never snapshotted);
// terminal emission and ownership stay with the caller; PI session creation
// (piSessionLock) is never touched. OutEvent lives in index.ts;
// healthDecisionFor/stallTelemetryFor are re-exported from index.ts.

import type {
  CompactionEndPayload,
  InflightTool,
  OutEvent,
  ToolDurationTracker,
} from "./index";

// SDK events cross an untyped boundary; the original handler read them the same way.
type SdkEvent = any;
type EmitEvent = (obj: OutEvent) => void;

/** Narrow structural view of the live PI session (PI SDK stays external). */
export interface QueryEventSession {
  subscribe(listener: (event: unknown) => void): () => void;
  steer(prompt: string): Promise<unknown>;
}

/**
 * Everything the monitor needs from the caller. Getters are evaluated per
 * event/tick (never snapshotted); the caller owns the terminal/cancel flags,
 * turn counter, chat-session registry and session lifecycle.
 */
export interface QueryEventContext {
  /** Fixed correlation id for this request (`req.request_id || ""`). */
  requestID: string;
  /** Raw NDJSON emitter (index.ts `emit`); the monitor adds `request_id`. */
  emit: (event: OutEvent) => void;
  /** Per-event correlation: `safeRequestID(chatSessions.get(cKey)?.currentReqId || reqId)` — resolved on every event so late events correlate with the request that currently owns the chat key; never pre-sanitize or cache. */
  resolveCurrentRequestID: () => string;
  /** Caller terminal flag: once set, late SDK events are suppressed. */
  isTerminalEmitted: () => boolean;
  /** Caller cancel flag: stops the health monitor on cancel. */
  isCanceled: () => boolean;
  /** Bounded `turnCount` increment owned by the caller (turn_end case). */
  onTurnEnd: () => void;
  /** Request-local tool-duration tracker; caller owns creation/teardown. */
  toolDurations: ToolDurationTracker;
  /** Operational log (index.ts `redactedLog`): IDs and config only. */
  log: (message: string) => void;
  // Shared index.ts sanitizers/telemetry helpers, injected to avoid a runtime
  // import cycle (index.ts -> query-events.ts); index.ts stays their owner.
  sanitizeBridgeText: (value: unknown, maxRunes: number) => string;
  maxEventTextRunes: number;
  safeLabel: (value: unknown, fallback: string) => string;
  safeToolCallID: (value: unknown) => string;
  sanitizeToolInput: (value: unknown, depth?: number) => unknown;
  textFromContent: (content: unknown) => string;
  boundedCounter: (value: unknown) => number | undefined;
  compactionReason: (raw: unknown) => "manual" | "automatic" | "unknown";
  compactionEndPayload: (args: {
    reason: "manual" | "automatic" | "unknown"; tokensBefore: number;
    success: boolean; errored: boolean; tokensAfter?: number; durationMs?: number;
  }) => CompactionEndPayload;
  measuredElapsed: (startedAt: number | undefined, now?: number) => number | undefined;
  /** index.ts `boundedElapsedMs`: clamps elapsed into [0, MAX_DURATION_MS]. */
  clampElapsedMs: (value: number) => number;
}

export interface QueryEventMonitor {
  /** Detaches the SDK subscription and drops request-local telemetry captured by its closure (the original `unsubPersistent`). Store as `ChatSessionState.unsubPersistent`. */
  unsubscribe(): void;
  /** Request `finally` teardown: stops the health timer, clears telemetry. Does NOT unsubscribe (the subscription outlives the request for steer/follow-up/abort). */
  dispose(): void;
}

/** Request-local mutable state of one attached monitor. */
interface QueryEventMonitorState {
  lastEventTime: number;
  turnStartedAt: number | undefined;
  turnFirstChunkSeen: boolean;
  compactionStartAt: number | undefined;
  compactionEndObserved: boolean;
  stallSteerSent: boolean; stallUrgentSent: boolean;
  toolSlowWarnedFor: string | null;
  healthTimer: ReturnType<typeof setInterval> | undefined;
}

/**
 * Attaches the SDK event subscription + tool-aware health monitor to a live
 * session, translating SDK events into NDJSON OutEvents. Usage (runQuery in
 * query.ts, after session bind, before storing the chat session):
 *   const events = attachQueryEventMonitor({ requestID: reqId, emit, ... }, liveSession);
 *   // ChatSessionState.unsubPersistent = events.unsubscribe; finally: events.dispose()
 */
export function attachQueryEventMonitor(
  ctx: QueryEventContext, session: QueryEventSession,
): QueryEventMonitor {
  const state: QueryEventMonitorState = {
    // Seeded now so the initial silence window is covered even if turn_start is missed.
    lastEventTime: Date.now(),
    turnStartedAt: Date.now(),
    turnFirstChunkSeen: false,
    compactionStartAt: undefined, compactionEndObserved: false,
    stallSteerSent: false, stallUrgentSent: false,
    toolSlowWarnedFor: null,
    healthTimer: undefined,
  };
  const rawUnsub = session.subscribe(createSubscriptionListener(ctx, state));
  state.healthTimer = startHealthMonitor(ctx, session, state);
  return {
    // Subscription outlives this request (stays for steer/followUp); tearing
    // it down must also drop request-local telemetry captured by its closure.
    unsubscribe: () => {
      ctx.toolDurations.clear();
      state.compactionStartAt = undefined;
      state.compactionEndObserved = false;
      rawUnsub();
    },
    dispose: () => {
      if (state.healthTimer) clearInterval(state.healthTimer);
      ctx.toolDurations.clear();
      state.compactionStartAt = undefined;
    },
  };
}

function createSubscriptionListener(
  ctx: QueryEventContext, state: QueryEventMonitorState,
): (event: unknown) => void {
  return (event) => {
    try {
      if (ctx.isTerminalEmitted()) return;
      const sdkEvent = event as SdkEvent;
      const rid = ctx.resolveCurrentRequestID();
      const eReq = (obj: OutEvent) => ctx.emit({ ...obj, request_id: rid });
      dispatchSdkEvent(ctx, state, sdkEvent, rid, eReq);
    } catch (err: unknown) {
      // A malformed SDK callback must not tear down the persistent
      // subscription or kill the Bridge process. Emit only a bounded log.
      ctx.log(`malformed SDK event ignored: ${err instanceof Error ? err.message : String(err)}`);
    }
  };
}

function dispatchSdkEvent(
  ctx: QueryEventContext, state: QueryEventMonitorState, sdkEvent: SdkEvent, rid: string, eReq: EmitEvent,
): void {
  // lastEventTime is only updated on content-producing events so lifecycle
  // events (turn_start/end, compactions, retries) don't mask real stalls.
  switch (sdkEvent?.type) {
    case "message_update":
      handleMessageUpdate(ctx, state, sdkEvent, eReq);
      break;
    case "tool_execution_start":
      handleToolExecutionStart(ctx, state, sdkEvent, rid, eReq);
      break;
    case "tool_execution_end":
      handleToolExecutionEnd(ctx, state, sdkEvent, eReq);
      break;
    case "agent_start":
      eReq({ event: "agent_start" });
      break;
    case "agent_end":
      eReq({ event: "agent_end" });
      break;
    case "turn_start":
      // A new turn means a new provider request: from here until the
      // first chunk the silence is prefill (provider_wait), not a stall.
      state.turnStartedAt = Date.now();
      state.turnFirstChunkSeen = false;
      eReq({ event: "turn_start" });
      break;
    case "turn_end":
      ctx.onTurnEnd();
      eReq({ event: "turn_end" });
      break;
    case "auto_retry_start":
      eReq({
        event: "auto_retry_start", attempt: ctx.boundedCounter(sdkEvent.attempt),
        max_attempts: ctx.boundedCounter(sdkEvent.maxAttempts),
        error: ctx.safeLabel(sdkEvent.errorMessage, "unknown"),
      });
      break;
    case "auto_retry_end":
      eReq({
        event: "auto_retry_end", success: sdkEvent.success === true,
        attempt: ctx.boundedCounter(sdkEvent.attempt),
        error: ctx.safeLabel(sdkEvent.finalError, "unknown"),
      });
      break;
    case "compaction_start":
      handleCompactionStart(ctx, state, sdkEvent, eReq);
      break;
    case "compaction_end":
      handleCompactionEnd(ctx, state, sdkEvent, eReq);
      break;
    default:
      break;
  }
}

function handleMessageUpdate(
  ctx: QueryEventContext, state: QueryEventMonitorState, sdkEvent: SdkEvent, eReq: EmitEvent,
): void {
  state.lastEventTime = Date.now();
  markFirstChunk(ctx, state);
  const update = sdkEvent.assistantMessageEvent;
  if (update?.type === "text_delta" && typeof update.delta === "string") {
    eReq({ event: "assistant", text: ctx.sanitizeBridgeText(update.delta, ctx.maxEventTextRunes) });
  }
}

function handleToolExecutionStart(
  ctx: QueryEventContext, state: QueryEventMonitorState, sdkEvent: SdkEvent, rid: string, eReq: EmitEvent,
): void {
  state.lastEventTime = Date.now();
  markFirstChunk(ctx, state);
  const safeName = ctx.safeLabel(sdkEvent.toolName, "tool");
  const safeID = ctx.toolDurations.start(sdkEvent.toolCallId, Date.now(), safeName);
  ctx.log(`tool: ${safeName} id=${safeID} rid=${rid}`);
  // Keep the legacy id field while adding the explicit field used by Go to
  // pair the safe start/result identifiers.
  eReq({ event: "tool_use", id: safeID, tool_call_id: safeID, name: safeName, input: ctx.sanitizeToolInput(sdkEvent.args) });
}

function handleToolExecutionEnd(
  ctx: QueryEventContext, state: QueryEventMonitorState, sdkEvent: SdkEvent, eReq: EmitEvent,
): void {
  state.lastEventTime = Date.now();
  markFirstChunk(ctx, state);
  const pair = ctx.toolDurations.endWithID(sdkEvent.toolCallId);
  const safeID = pair?.toolCallID ?? ctx.safeToolCallID(sdkEvent.toolCallId);
  // duration_ms is telemetry only: never add command, args/raw result.
  // tool_call_id is a safe request-local correlation digest;
  // duration_measured marks an observed start/end pair.
  eReq({
    event: "tool_result",
    content: ctx.textFromContent(sdkEvent.result?.content),
    tool_call_id: safeID,
    ...(pair ? { duration_measured: true, duration_ms: pair.durationMs } : {}),
  });
}

function handleCompactionStart(
  ctx: QueryEventContext, state: QueryEventMonitorState, sdkEvent: SdkEvent, eReq: EmitEvent,
): void {
  if (state.compactionStartAt === undefined) {
    state.compactionStartAt = Date.now();
    state.compactionEndObserved = false;
    eReq({ event: "compaction_start", reason: ctx.compactionReason(sdkEvent.reason) });
  }
}

function handleCompactionEnd(
  ctx: QueryEventContext, state: QueryEventMonitorState, sdkEvent: SdkEvent, eReq: EmitEvent,
): void {
  if (state.compactionEndObserved) return;
  state.compactionEndObserved = true;
  const result = sdkEvent.result as Record<string, unknown> | undefined;
  const tokensBefore = ctx.boundedCounter(result?.tokensBefore) ?? 0;
  const tokensAfter = ctx.boundedCounter(result?.estimatedTokensAfter);
  const durationMs = ctx.measuredElapsed(state.compactionStartAt);
  state.compactionStartAt = undefined;
  eReq(ctx.compactionEndPayload({
    reason: ctx.compactionReason(sdkEvent.reason),
    tokensBefore,
    success: !!result && sdkEvent.aborted !== true && typeof sdkEvent.errorMessage !== "string",
    errored: !result || sdkEvent.aborted === true || typeof sdkEvent.errorMessage === "string",
    tokensAfter,
    durationMs,
  }));
}

function markFirstChunk(ctx: QueryEventContext, state: QueryEventMonitorState): void {
  if (state.turnFirstChunkSeen) return;
  state.turnFirstChunkSeen = true;
  if (state.turnStartedAt !== undefined) {
    const waited = ctx.measuredElapsed(state.turnStartedAt, Date.now());
    if (waited !== undefined && waited >= 1_000) {
      ctx.log(`provider first chunk after ${Math.round(waited / 1000)}s (rid=${ctx.requestID})`);
    }
  }
}

// Health check: monitor for stalls during active query.
// Tool-aware: while a tool is executing, its silence is not a model stall.
//   - tool_running every tick proves the tool is alive (progress, live-only)
//   - tool_slow once per tool beyond TOOL_SLOW_WARN_MS (honest warning)
//   - stall/steer only when no tool is in flight (model genuinely silent)
// Stall/steer NDJSON events are telemetry only (source=bridge_health);
// they are never user-facing text and never carry the steer payload.
function startHealthMonitor(
  ctx: QueryEventContext, session: QueryEventSession, state: QueryEventMonitorState,
): ReturnType<typeof setInterval> {
  return setInterval(() => {
    if (ctx.isTerminalEmitted() || ctx.isCanceled()) {
      clearInterval(state.healthTimer);
      return;
    }
    const now = Date.now();
    const silent = now - state.lastEventTime;
    const inflight = ctx.toolDurations.inflight(now);
    const inflightID = inflight?.toolCallID ?? null;
    // True while the provider still owes us the first chunk of this turn.
    const awaitingFirstChunk = state.turnStartedAt !== undefined && !state.turnFirstChunkSeen;

    // A different (or finished) tool resets the once-per-tool slow warning.
    if (state.toolSlowWarnedFor !== null && state.toolSlowWarnedFor !== inflightID) {
      state.toolSlowWarnedFor = null;
    }

    // Resumed activity — an in-flight tool (silence belongs to the command)
    // or a provider still prefilling (silence belongs to the request) —
    // clears the stall escalation flags.
    if (silent < 30_000 || inflight || awaitingFirstChunk) {
      state.stallSteerSent = false;
      state.stallUrgentSent = false;
    }
    if (silent >= 30_000 && !inflight) {
      // Prefill and model silence look identical on the wire but mean
      // different things: keep the log honest about which one this is.
      ctx.log(
        awaitingFirstChunk
          ? `provider wait: no first chunk yet after ${Math.round(silent / 1000)}s (rid=${ctx.requestID})`
          : `streaming stall: no PI SDK events for ${Math.round(silent / 1000)}s (rid=${ctx.requestID})`,
      );
    }

    const decision = healthDecisionFor({
      silentMs: silent,
      inflight,
      awaitingFirstChunk,
      stallWarningSent: state.stallSteerSent,
      stallUrgentSent: state.stallUrgentSent,
      toolSlowWarned: state.toolSlowWarnedFor !== null,
    });
    applyHealthDecision(ctx, session, state, decision, silent, inflight);
  }, HEALTH_TICK_MS);
}

function applyHealthDecision(
  ctx: QueryEventContext, session: QueryEventSession, state: QueryEventMonitorState,
  decision: HealthDecision, silent: number, inflight: InflightTool | null,
): void {
  const emitFixed = (obj: OutEvent) => ctx.emit({ ...obj, request_id: ctx.requestID });
  if (decision.toolRunning) {
    emitFixed({
      event: "tool_running", tool_call_id: decision.toolRunning.toolCallID, name: decision.toolRunning.name,
      elapsed_ms: ctx.clampElapsedMs(decision.toolRunning.elapsedMs), source: "bridge_health",
    });
  }
  if (decision.providerWaitMs !== undefined) {
    // Live-only progress: the provider is computing (prefill / slow
    // model). Never persisted, never a stall, never a steer.
    emitFixed({ event: "provider_wait", elapsed_ms: ctx.clampElapsedMs(decision.providerWaitMs), source: "bridge_health" });
  }
  if (decision.toolSlow && inflight) {
    state.toolSlowWarnedFor = inflight.toolCallID;
    ctx.log(`tool slow: ${inflight.name} running for ${Math.round(inflight.elapsedMs / 1000)}s (rid=${ctx.requestID})`);
    emitFixed({
      event: "tool_slow", tool_call_id: inflight.toolCallID, name: inflight.name,
      elapsed_ms: ctx.clampElapsedMs(inflight.elapsedMs), source: "bridge_health",
    });
  }
  if (decision.stall === "warning") {
    state.stallSteerSent = true;
    emitFixed({ event: "stall", severity: "warning", silent_ms: silent, source: "bridge_health" });
  }
  if (decision.stall === "urgent") {
    state.stallUrgentSent = true;
    emitFixed({ event: "stall", severity: "urgent", silent_ms: silent, source: "bridge_health" });
  }
  if (decision.steer === "warning") {
    sendStallSteer(ctx, session, "warning", silent);
  }
  if (decision.steer === "urgent") {
    sendStallSteer(ctx, session, "urgent", silent);
  }
}

const STALL_STEER_WARNING_PROMPT =
  "Continue please. You have been silent for over a minute. " +
  "If you have finished your current task, present your findings.";
const STALL_STEER_URGENT_PROMPT =
  "You have been silent for over 2 minutes. " +
  "Stop your current activity and present a summary of what you have done so far.";

function sendStallSteer(
  ctx: QueryEventContext, session: QueryEventSession, severity: "warning" | "urgent", silent: number,
): void {
  const prompt = severity === "urgent" ? STALL_STEER_URGENT_PROMPT : STALL_STEER_WARNING_PROMPT;
  const label = severity === "urgent" ? "stall urgent steer" : "stall steer";
  const emitFixed = (obj: OutEvent) => ctx.emit({ ...obj, request_id: ctx.requestID });
  try {
    session.steer(prompt).then(() => {
      // Telemetry only when the steer was actually delivered; a failed
      // steer must not be recorded as if it happened (timeline honesty).
      emitFixed({ event: "steer", severity, silent_ms: silent, source: "bridge_health" });
      ctx.log(`${label} sent at ${Math.round(silent / 1000)}s (rid=${ctx.requestID})`);
    }).catch((err: unknown) => {
      ctx.log(`${label} failed: ${err instanceof Error ? err.message : String(err)}`);
    });
  } catch (err: unknown) {
    ctx.log(`${label} failed (sync): ${err instanceof Error ? err.message : String(err)}`);
  }
}

// Tool-aware health thresholds. A tool in flight means the silence belongs to
// the tool, not the model: emit tool_running (progress), never stall/steer.
// tool_slow is an honest, once-per-tool warning for a genuinely long command.
const TOOL_SLOW_WARN_MS = 10 * 60 * 1000;
// HEALTH_TICK_MS is the health-monitor cadence: stall/steer thresholds are
// evaluated, tool_running and provider_wait are emitted, at this rate.
const HEALTH_TICK_MS = 15_000;
// Provider wait: the window between a turn starting and its first streamed
// chunk. The provider is prefilling the prompt — legitimate work that can
// dominate latency (observed ~500 tok/s: 52s/28k, 185s/92k, ~4min/366k).
// Silence here is the provider's, never the model's: progress, never stall/steer.
const PROVIDER_WAIT_TICK_MS = 15_000;

export interface HealthDecisionInput {
  silentMs: number;
  inflight: InflightTool | null;
  /** True while the current turn has not produced its first streamed chunk yet (prefill at the provider, not a stalled model). */
  awaitingFirstChunk: boolean;
  stallWarningSent: boolean;
  stallUrgentSent: boolean;
  toolSlowWarned: boolean;
}

export interface HealthDecision {
  toolRunning?: InflightTool;
  toolSlow?: boolean;
  /** Milliseconds spent waiting for the provider's first chunk of this turn. */
  providerWaitMs?: number;
  stall?: "warning" | "urgent";
  steer?: "warning" | "urgent";
}

/**
 * Pure tool- and provider-aware health decision for the streaming monitor.
 * While a tool executes, SDK-event silence is expected: emit `toolRunning`
 * (progress), never `stall`/`steer` (would stop a legitimate command);
 * `toolSlow` fires once per tool beyond TOOL_SLOW_WARN_MS. While the provider
 * owes the first chunk, silence is prefill: emit `providerWaitMs`, never
 * `stall`/`steer` — the SDK drains steering only at the next turn, so a steer
 * arrives *after* the answer (observed 2026-09-11: an urgent steer after a
 * successful memory write bought a duplicate assistant turn). Before the
 * first chunk, the historical stall/steer ladder is preserved.
 */
export function healthDecisionFor(input: HealthDecisionInput): HealthDecision {
  const out: HealthDecision = {};
  const { inflight, silentMs } = input;
  if (inflight) {
    out.toolRunning = inflight;
    if (inflight.elapsedMs >= TOOL_SLOW_WARN_MS && !input.toolSlowWarned) {
      out.toolSlow = true;
    }
    return out;
  }
  if (input.awaitingFirstChunk) {
    if (silentMs >= PROVIDER_WAIT_TICK_MS) {
      out.providerWaitMs = silentMs;
    }
    return out;
  }
  if (silentMs >= 60_000 && !input.stallWarningSent) {
    out.stall = "warning";
    out.steer = "warning";
  }
  if (silentMs >= 120_000 && !input.stallUrgentSent) {
    out.stall = "urgent";
    out.steer = "urgent";
  }
  return out;
}

/**
 * Narrow stall-only projection for callers/tests without tool or provider
 * state; delegates to healthDecisionFor so thresholds have one source.
 */
export function stallTelemetryFor(
  silentMs: number,
  warningSent: boolean,
  urgentSent: boolean,
): { stall?: "warning" | "urgent"; steer?: "warning" | "urgent" } {
  const decision = healthDecisionFor({
    silentMs,
    inflight: null,
    awaitingFirstChunk: false,
    stallWarningSent: warningSent,
    stallUrgentSent: urgentSent,
    toolSlowWarned: true,
  });
  const out: { stall?: "warning" | "urgent"; steer?: "warning" | "urgent" } = {};
  if (decision.stall) out.stall = decision.stall;
  if (decision.steer) out.steer = decision.steer;
  return out;
}
