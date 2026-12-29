// bridge/query.ts — query orchestration and request-local state (task 2.4 of
// openspec/changes/bridge-responsibility-split). runQuery owns the per-request
// lifecycle: scope derivation, the claim-first ownership order, cancellation/
// timeout wiring and the try/catch/finally pipeline that delegates to
// query-session.ts (acquisition/publication), query-events.ts (SDK
// subscription/health) and query-result.ts (prompt/terminal/metrics), with
// handleQuery's exact cleanup order preserved.
//
// index.ts keeps the shared registries (chatSessions, chatSessionOwners,
// activeRequests), the NDJSON emitter, the serialized PI session factory and
// the sanitization/telemetry primitives; every operation arrives through
// QueryRuntimeDeps, so this module has NO runtime import cycle with index.ts
// and duplicates no registry. Concurrency invariants are unchanged: PI
// session creation only ever goes through the injected serialized callback
// (gotchas/bridge-concurrent-session-creation) and failed sessions are
// disposed exactly via cleanupQuerySessionFailure
// (gotchas/pi-temporary-session-disposal).
import type {
  ActiveRequest,
  BridgeSessionRequestLifecycle,
  ChatSessionState,
  CompactionEndPayload,
  ExecutionMetrics,
  OutEvent,
  PiAgentSession,
  QueryCancellationLifecycle,
  RegisteredToolSession,
  Request,
  SecurityContext,
  SessionUsageSnapshot,
  ToolDurationTracker,
} from "./index";
import { attachQueryEventMonitor } from "./query-events";
import type { QueryEventContext, QueryEventMonitor } from "./query-events";
import {
  cleanupQuerySessionFailure,
  createQuerySessionContext,
  prepareQuerySession,
  publishQuerySession,
  releaseQueryChatOwnership,
} from "./query-session";
import type { QueryChatOptions, QuerySessionContext } from "./query-session";
import {
  captureQueryUsageBaseline,
  detectQueryPiError,
  emitQueryResultTerminal,
  sendQueryPrompt,
} from "./query-result";
import type { QueryResultContext, QuerySessionStatsLike } from "./query-result";

// ── Runtime context supplied by index.ts ────────────────────────────────────

/** Everything query.ts needs from index.ts. index.ts is the single owner of
 * the shared registries, the NDJSON emitter, the serialized PI session
 * factory and the sanitization/telemetry primitives; each arrives as a narrow
 * callback or value, so query.ts never touches a map directly and keeps no
 * runtime import cycle with index.ts. */
export interface QueryRuntimeDeps {
  // Emission, operational log and error redaction (index.ts owners).
  emit: (event: OutEvent) => void;
  log: (message: string) => void;
  redact: (message: string) => string;
  // Chat identity and the ownership/session registries (single owner:
  // index.ts). query.ts only ever calls these narrow callbacks.
  chatKey: (chatID: number, threadID: number, userID?: number) => string;
  claimChatOwner: (key: string) => symbol;
  ownsChat: (key: string, owner: symbol) => boolean;
  cleanupChat: (key: string, expectedOwner?: symbol) => Promise<void>;
  lookupChatSession: (key: string) => ChatSessionState | undefined;
  hasChatSession: (key: string) => boolean;
  deleteChatOwner: (key: string) => void;
  registerChatSession: (key: string, owner: symbol, state: ChatSessionState) => boolean;
  rememberSessionInfo: (sessionId: string, sessionFile: string | undefined) => void;
  // PI session lifecycle. createPiSession is index.ts's serialized wrapper
  // (createPiSessionSerializer → createPiSessionSerialized, or the test
  // seam); never wire an unserialized creation path here — concurrent
  // extension loading crashes the bridge.
  createPiSession: (options: QueryChatOptions | undefined) => Promise<{ session: PiAgentSession }>;
  disposeSession: (session: PiAgentSession) => Promise<void>;
  createRequestLifecycle: () => BridgeSessionRequestLifecycle;
  createCancellationLifecycle: (deps: {
    emitTerminal: (event: OutEvent) => void;
    cleanup: () => Promise<void>;
    release: () => void;
  }) => QueryCancellationLifecycle;
  // Active-request registry (cancel/abort dispatch).
  setActiveRequest: (reqId: string, request: ActiveRequest) => void;
  getActiveRequest: (reqId: string) => ActiveRequest | undefined;
  deleteActiveRequest: (reqId: string) => void;
  // Extension-tool settling and the security hook.
  translateTools: (allowed: string[] | undefined, disallowed: string[] | undefined) => string[] | undefined;
  waitForTools: (session: RegisteredToolSession, expected: readonly string[]) => Promise<string[]>;
  installSecurityHook: (
    session: PiAgentSession,
    security: SecurityContext,
    cronCLIPath?: string,
    softRules?: boolean,
  ) => () => void;
  // Result telemetry and failure terminal.
  safeRequestID: (value: unknown) => string;
  snapshotUsage: (stats: QuerySessionStatsLike | null | undefined) => SessionUsageSnapshot | undefined;
  executionMetrics: (
    before: SessionUsageSnapshot | undefined,
    after: SessionUsageSnapshot | undefined,
    turnCount: number,
  ) => ExecutionMetrics | undefined;
  startIdleTimer: (sessionState: ChatSessionState, key: string) => void;
  createToolDurationTracker: () => ToolDurationTracker;
  emitQueryFailureTerminal: (lifecycle: QueryCancellationLifecycle, err: unknown, log?: (raw: string) => void) => void;
  // Event-translation primitives injected into QueryEventContext.
  sanitizeBridgeText: (value: unknown, maxRunes: number) => string;
  maxEventTextRunes: number;
  maxCounterValue: number;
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
  clampElapsedMs: (value: number) => number;
}

// ── Request scope and local state ───────────────────────────────────────────

/** Query timeout for a single request (was handleQuery's `timeoutMs`). */
const QUERY_TIMEOUT_MS = 30 * 60 * 1000;

/** The request scope plus its request-local mutable state — the "estado
 * local do pedido" this module owns. Built once per request by
 * createQueryRequest, then mutated by runQuery and its builders in the same
 * order handleQuery did. Telemetry state is request-local: never shared
 * between requests or with handleCompactSession; dropped by the event
 * monitor's dispose() in the finally. */
interface QueryRequest {
  readonly req: Request;
  readonly reqId: string;
  readonly cKey: string;
  readonly emitReq: (event: OutEvent) => void;
  readonly startedAt: number;
  readonly sessionLifecycle: BridgeSessionRequestLifecycle;
  readonly toolDurations: ToolDurationTracker;
  canceled: boolean;
  terminalEmitted: boolean;
  turnCount: number;
  timeout: ReturnType<typeof setTimeout> | undefined;
  activeRequest: ActiveRequest | undefined;
  events: QueryEventMonitor | undefined;
}

export function createQueryRequest(req: Request, deps: QueryRuntimeDeps): QueryRequest {
  const opts = req.options;
  const reqId = req.request_id || "";
  const chatID = opts?.chat_id || opts?.security?.chat_id || 0;
  const threadID = opts?.thread_id ?? opts?.security?.thread_id ?? 0;
  const userID = opts?.user_id ?? opts?.security?.user_id ?? 0;

  // Operational log: IDs and non-sensitive configuration only — never the
  // prompt text.
  deps.log(
    `query start — rid=${reqId} chat=${chatID} thread=${threadID} user=${userID} provider=${opts?.provider ?? "default"} model=${opts?.model ?? "default"} resume=${opts?.resume ?? "none"}`,
  );

  return {
    req,
    reqId,
    cKey: deps.chatKey(chatID, threadID, userID),
    emitReq: (event) => deps.emit({ ...event, request_id: reqId }),
    startedAt: Date.now(),
    sessionLifecycle: deps.createRequestLifecycle(),
    toolDurations: deps.createToolDurationTracker(),
    canceled: false,
    terminalEmitted: false,
    turnCount: 0,
    timeout: undefined,
    activeRequest: undefined,
    events: undefined,
  };
}

// ── Context builders ────────────────────────────────────────────────────────

/** Session context wired against the claimed owner (query-session.ts).
 * Mirrors handleQuery: the claim happens exactly once inside
 * createQuerySessionContext, before any await of the request. */
function buildQuerySessionContext(
  request: QueryRequest,
  deps: QueryRuntimeDeps,
): QuerySessionContext {
  const ctx = createQuerySessionContext({
    reqId: request.reqId,
    chatKey: request.cKey,
    options: request.req.options,
    binding: request.sessionLifecycle,
    log: deps.log,
    isRequestCanceled: () => request.canceled,
    ownsChat: () => deps.ownsChat(request.cKey, ctx.sessionOwner),
    createPiSession: (options) => deps.createPiSession(options),
    disposeSession: deps.disposeSession,
    cleanupChat: (expectedOwner) => deps.cleanupChat(request.cKey, expectedOwner),
    lookupChatSession: () => deps.lookupChatSession(request.cKey),
    hasChatSession: () => deps.hasChatSession(request.cKey),
    deleteChatOwner: () => { deps.deleteChatOwner(request.cKey); },
    registerChatSession: (chatState) =>
      deps.registerChatSession(request.cKey, ctx.sessionOwner, chatState),
    rememberSessionInfo: deps.rememberSessionInfo,
    translateTools: deps.translateTools,
    waitForTools: deps.waitForTools,
    installSecurityHook: deps.installSecurityHook,
    emitReq: request.emitReq,
    claimChatOwner: deps.claimChatOwner,
  });
  return ctx;
}

/** Cancellation/timeout wiring in handleQuery's exact order: lifecycle →
 * cancelActive → activeRequests.set → 30-minute timeout. */
function registerQueryCancellation(
  request: QueryRequest,
  deps: QueryRuntimeDeps,
  sessionOwner: symbol,
): QueryCancellationLifecycle {
  const lifecycle = deps.createCancellationLifecycle({
    emitTerminal: (event) => { request.terminalEmitted = true; request.emitReq(event); },
    cleanup: () => Promise.all([deps.cleanupChat(request.cKey, sessionOwner), request.sessionLifecycle.cancel()]).then(() => undefined),
    release: () => {
      if (request.activeRequest && deps.getActiveRequest(request.reqId) === request.activeRequest) {
        deps.deleteActiveRequest(request.reqId);
      }
    },
  });

  const cancelActive = async (reason: string): Promise<void> => {
    if (request.canceled) return;
    request.canceled = true;
    deps.log(`query cancel — rid=${request.reqId} reason=${reason}`);
    await lifecycle.cancel(reason);
  };

  request.activeRequest = { cancel: cancelActive, abort: lifecycle.abort };
  deps.setActiveRequest(request.reqId, request.activeRequest);
  request.timeout = setTimeout(async () => {
    deps.log(`query timeout — rid=${request.reqId} no result after 30 minutes`);
    await cancelActive("query timeout: no result after 30 minutes");
  }, QUERY_TIMEOUT_MS);

  return lifecycle;
}

/** Result context (query-result.ts): prompt/image dispatch, PI SDK error
 * detection, terminal emission, per-execution metrics, idle timer. */
function buildQueryResultContext(
  request: QueryRequest,
  deps: QueryRuntimeDeps,
  sessionOwner: symbol,
  lifecycle: QueryCancellationLifecycle,
): QueryResultContext {
  return {
    reqId: request.reqId,
    chatKey: request.cKey,
    prompt: request.req.prompt,
    images: request.req.options?.images,
    sessionOwner,
    log: deps.log,
    redact: deps.redact,
    isTerminalEmitted: () => request.terminalEmitted,
    isRequestCanceled: () => request.canceled,
    emitTerminalOnce: (event) => lifecycle.emitTerminalOnce(event),
    classifyCompletion: (evidence) => lifecycle.classifyCompletion(evidence),
    snapshotUsage: (stats) => deps.snapshotUsage(stats),
    computeExecutionMetrics: (before, after, turns) => deps.executionMetrics(before, after, turns),
    lookupChatSession: () => deps.lookupChatSession(request.cKey),
    startIdleTimer: (sessionState, key) => deps.startIdleTimer(sessionState, key),
  };
}

/** Event context (query-events.ts): SDK subscription, OutEvent translation,
 * tool/compaction telemetry and the health monitor. */
function buildQueryEventContext(request: QueryRequest, deps: QueryRuntimeDeps): QueryEventContext {
  return {
    requestID: request.reqId,
    emit: deps.emit,
    resolveCurrentRequestID: () =>
      deps.safeRequestID(deps.lookupChatSession(request.cKey)?.currentReqId || request.reqId),
    isTerminalEmitted: () => request.terminalEmitted,
    isCanceled: () => request.canceled,
    onTurnEnd: () => { request.turnCount = Math.min(request.turnCount + 1, deps.maxCounterValue); },
    toolDurations: request.toolDurations,
    log: deps.log,
    sanitizeBridgeText: deps.sanitizeBridgeText,
    maxEventTextRunes: deps.maxEventTextRunes,
    safeLabel: deps.safeLabel,
    safeToolCallID: deps.safeToolCallID,
    sanitizeToolInput: deps.sanitizeToolInput,
    textFromContent: deps.textFromContent,
    boundedCounter: deps.boundedCounter,
    compactionReason: deps.compactionReason,
    compactionEndPayload: deps.compactionEndPayload,
    measuredElapsed: deps.measuredElapsed,
    clampElapsedMs: deps.clampElapsedMs,
  };
}

// ── Pipeline ────────────────────────────────────────────────────────────────

/** The request pipeline, in handleQuery's exact order: acquire → subscribe →
 * publish → metrics baseline → prompt → PI error detection → single terminal
 * result. */
async function executeQueryPipeline(
  request: QueryRequest,
  sessionCtx: QuerySessionContext,
  resultCtx: QueryResultContext,
  eventCtx: QueryEventContext,
): Promise<void> {
  // Session acquisition (query-session.ts): cleanup → ownership gate →
  // serialized PI session creation → bind → gates → remember →
  // extension-tool settling → system event.
  const prepared = await prepareQuerySession(sessionCtx);

  // Persistent SDK subscription + tool-aware health monitor. The
  // subscription outlives this request (steer/followUp/abort); the finally
  // disposes the monitor without cancelling the subscription.
  request.events = attachQueryEventMonitor(eventCtx, prepared.session);

  // Security hook + publication under ownership; the stored session keeps
  // events.unsubscribe as its persistent-subscription teardown.
  await publishQuerySession(sessionCtx, prepared, request.events.unsubscribe);

  // Metrics baseline → prompt → PI SDK error detection → single terminal
  // result (query-result.ts), with the owner-gated idle timer.
  const usageBefore = captureQueryUsageBaseline(resultCtx, prepared.session);
  await sendQueryPrompt(resultCtx, prepared.session);
  detectQueryPiError(resultCtx, prepared.session, request.turnCount);
  emitQueryResultTerminal(resultCtx, prepared.session, {
    sessionId: prepared.sessionId,
    startedAt: request.startedAt,
    turnCount: request.turnCount,
    usageBefore,
  });
}

/** Runs one query request: orchestration + request-local state, delegating
 * every responsibility to query-session.ts / query-events.ts /
 * query-result.ts. index.ts's handleQuery calls this with the runtime
 * context; the try/catch/finally cleanup order is handleQuery's original. */
export async function runQuery(req: Request, deps: QueryRuntimeDeps): Promise<void> {
  const request = createQueryRequest(req, deps);

  // Claim chat ownership first — createQuerySessionContext claims it exactly
  // once, before any await — then wire the query modules against the claimed
  // owner. The shared registries stay owned by index.ts; each context
  // receives narrow callbacks, never the maps (tasks 2.1–2.4 of
  // openspec/changes/bridge-responsibility-split).
  const sessionCtx = buildQuerySessionContext(request, deps);
  const sessionOwner = sessionCtx.sessionOwner;
  const lifecycle = registerQueryCancellation(request, deps, sessionOwner);
  const resultCtx = buildQueryResultContext(request, deps, sessionOwner, lifecycle);
  const eventCtx = buildQueryEventContext(request, deps);

  try {
    await executeQueryPipeline(request, sessionCtx, resultCtx, eventCtx);
  } catch (err: unknown) {
    // Remove a failed session whether setup stopped before storage or failed
    // after it was stored. Never clean a newer replacement for this request.
    await cleanupQuerySessionFailure(sessionCtx, sessionCtx.trackedSession);
    if (!request.terminalEmitted) {
      deps.emitQueryFailureTerminal(lifecycle, err, (raw) => deps.log(`query error: rid=${request.reqId} ${raw}`));
    }
  } finally {
    if (request.timeout) clearTimeout(request.timeout);
    // Stop the health timer and drop request-local telemetry. Does NOT
    // unsubscribe: the persistent subscription stays for steer/followUp/abort.
    request.events?.dispose();
    if (deps.getActiveRequest(request.reqId) === request.activeRequest) deps.deleteActiveRequest(request.reqId);
    request.sessionLifecycle.markSessionCreationComplete();
    // Ownership release is last. The session itself is NOT disposed here when
    // stored — it stays in chatSessions for steer/followUp/abort.
    releaseQueryChatOwnership(sessionCtx);
  }
}
