import { createInterface } from "node:readline";
import { appendFileSync, existsSync, mkdirSync, readFileSync, renameSync, statSync, truncateSync } from "node:fs";
import { homedir } from "node:os";
import { basename, dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { createHash } from "node:crypto";
import {
  createAgentSession,
  DefaultResourceLoader,
  getAgentDir,
  ModelRuntime,
  SessionManager,
  SettingsManager,
} from "@earendil-works/pi-coding-agent";
import type { ImageContent, TextContent } from "@earendil-works/pi-ai";

// ── Types ────────────────────────────────────────────────────────────────────

interface ImageAttachment {
  path?: string;
  data?: string;
  media_type?: string;
}

// Mirrors SecurityContext in internal/bridge/protocol.go.
export interface SecurityContext {
  enabled: boolean;
  profile: "observe" | "read_only" | "edit_project" | "execute_safe" | "privileged";
  mode: "warn" | "block";
  cwd: string;
  sensitive_paths?: string[];
  allowed_outside_cwd?: string[];
  chat_id?: number;
  thread_id?: number;
  user_id?: number;
  agent_name?: string;
  request_id?: string;
  request_source?: "chat" | "cron";
  allowed_mcp_servers?: string[];
  mcp_config_hash?: string;
}

// Mirrors RequestOptions in internal/bridge/protocol.go. The legacy Claude SDK
// fields (max_turns, permission_mode, mcp_servers, agents, disabled_tools)
// have no analogue in the PI SDK and were dropped.
interface RequestOptions {
  provider?: string;
  model?: string;
  cwd?: string;
  system_prompt?: string;
  resume?: string;
  allowed_tools?: string[];
  disallowed_tools?: string[];
  continue?: boolean;
  no_user_settings?: boolean;
  persist_session?: boolean;
  images?: ImageAttachment[];
  security?: SecurityContext;
  chat_id?: number;
  thread_id?: number;
  user_id?: number;
}

interface Request {
  command: string;
  prompt: string;
  request_id?: string;
  target_request_id?: string;
  refresh?: boolean;
  options?: RequestOptions;
}

interface OutEvent {
  event: string;
  request_id?: string;
  [key: string]: unknown;
}

interface SessionLookup {
  id: string;
  file?: string;
}

// Bounded LRU-ish cache of session id → session file. The bridge is long-lived
// in daemon mode, so an unbounded map would grow over time. Insertion-ordered
// Map iteration lets us evict the oldest entry once we hit the cap.
const MAX_SESSION_CACHE = 256;
const sessionByID = new Map<string, SessionLookup>();
let lastSessionID = "";

export interface ActiveRequest {
  cancel(reason: string): Promise<void>;
  abort?(runAbort: () => Promise<void>): Promise<void>;
}

type PiAgentSession = Awaited<ReturnType<typeof createAgentSession>>["session"];
type ChatSessionOwner = symbol;

// Public AgentSession members used by the bridge lifecycle adapter. Keeping
// this boundary structural also makes it possible to exercise teardown with a
// deterministic fake without depending on PI SDK internals.
export interface BridgeSession {
  bindExtensions(bindings: { mode: "print" }): Promise<void>;
  extensionRunner: {
    emit(event: { type: "session_shutdown"; reason: "quit" }): Promise<unknown>;
  };
  dispose(): void;
}

export interface ChatSessionState {
  session: PiAgentSession;
  owner: ChatSessionOwner;
  sessionId: string;
  sessionFile: string | undefined;
  currentReqId: string;
  cwd: string;
  unsubPersistent: () => void;
  unsubHook?: () => void;
  idleTimer?: ReturnType<typeof setTimeout>;
  createdAt: number;
}

interface SessionHistoryMessage {
  sender: "Igor" | "Aurelia";
  text: string;
  timestamp?: string;
}

export const activeRequests = new Map<string, ActiveRequest>();
export const chatSessions = new Map<string, ChatSessionState>();

export const chatSessionOwners = new Map<string, ChatSessionOwner>();

/**
 * Publish a session only while its request still owns the chat key.
 *
 * The bridge's query setup awaits extension binding. A newer query can claim
 * the same key during that await, so the ownership check must be adjacent to
 * the map insertion rather than performed only before the await.
 */
export function registerSessionIfOwner<T>(
  owners: ReadonlyMap<string, ChatSessionOwner>,
  sessions: Map<string, T>,
  key: string,
  owner: ChatSessionOwner,
  session: T,
): boolean {
  if (owners.get(key) !== owner) return false;
  sessions.set(key, session);
  return true;
}

/**
 * Remove a session only if the caller still owns the chat key.
 *
 * Returning the removed value lets the caller dispose exactly that session;
 * a stale caller gets no value and therefore cannot dispose the replacement.
 */
export function removeSessionIfOwner<T>(
  owners: ReadonlyMap<string, ChatSessionOwner>,
  sessions: Map<string, T>,
  key: string,
  owner: ChatSessionOwner,
): T | undefined {
  if (owners.get(key) !== owner) return undefined;
  const session = sessions.get(key);
  if (session === undefined) return undefined;
  sessions.delete(key);
  return session;
}

interface PendingChatCleanup {
  owner: ChatSessionOwner;
  promise: Promise<void>;
}

const pendingChatCleanups = new Map<string, PendingChatCleanup>();

export function claimChatSessionOwner(key: string): ChatSessionOwner {
  const owner = Symbol(`chat-session:${key}`);
  chatSessionOwners.set(key, owner);
  return owner;
}

function ownsChatSession(key: string, owner: ChatSessionOwner): boolean {
  return chatSessionOwners.get(key) === owner;
}

interface BridgeSessionLifecycle {
  // Extension modules are loaded by resourceLoader.reload() before the
  // session's bindExtensions() call. Keep that fact separate from binding
  // completion so a canceled pre-bind session still gets session_shutdown.
  extensionRuntimeLoaded: boolean;
  extensionActivationStarted: boolean;
  bindingCompleted: boolean;
  teardownPromise?: Promise<void>;
}

const bridgeSessionLifecycles = new WeakMap<BridgeSession, BridgeSessionLifecycle>();

function bridgeSessionLifecycleFor(session: BridgeSession): BridgeSessionLifecycle {
  const existing = bridgeSessionLifecycles.get(session);
  if (existing) return existing;

  const lifecycle: BridgeSessionLifecycle = {
    extensionRuntimeLoaded: false,
    extensionActivationStarted: false,
    bindingCompleted: false,
  };
  bridgeSessionLifecycles.set(session, lifecycle);
  return lifecycle;
}

function markBridgeSessionExtensionRuntimeLoaded(session: BridgeSession): void {
  bridgeSessionLifecycleFor(session).extensionRuntimeLoaded = true;
}

/**
 * Tear down a session through the public PI SDK lifecycle contract.
 *
 * AgentSession.dispose() only removes session-local listeners/resources. The
 * SDK's print/RPC hosts use AgentSessionRuntime.dispose(), which emits the
 * async session_shutdown extension event first. The bridge owns AgentSession
 * directly, so it mirrors that public ordering through the documented
 * session.extensionRunner getter and ExtensionRunner.emit() method.
 *
 * A session returned by the SDK factory is marked as having a loaded
 * extension runtime because resourceLoader.reload() runs before the bridge
 * can observe the session. Therefore pre-bind cancellation is covered too.
 * Once activation starts, even a rejected/partially-completed bind must
 * receive shutdown.
 * Cleanup errors are logged and swallowed so teardown cannot replace the
 * existing user-visible request result or error.
 */
export async function disposeBridgeSession(session: BridgeSession): Promise<void> {
  const lifecycle = bridgeSessionLifecycleFor(session);
  if (!lifecycle.teardownPromise) {
    // Defer the body until after the promise is stored. This makes concurrent
    // callers share one shutdown/dispose sequence and prevents re-entrancy
    // from an extension shutdown handler from starting a second sequence.
    lifecycle.teardownPromise = Promise.resolve().then(async () => {
      if (lifecycle.extensionRuntimeLoaded || lifecycle.extensionActivationStarted) {
        try {
          await session.extensionRunner.emit({ type: "session_shutdown", reason: "quit" });
        } catch (err: unknown) {
          redactedLog(
            `session teardown: session_shutdown failed: ${err instanceof Error ? err.message : String(err)}`,
          );
        }
      }

      try {
        session.dispose();
      } catch (err: unknown) {
        redactedLog(
          `session teardown: dispose failed: ${err instanceof Error ? err.message : String(err)}`,
        );
      }
    });
  }
  await lifecycle.teardownPromise;
}

export function chatKey(chatID: number, threadID: number, userID = 0): string {
  return `${chatID}:${threadID}:${userID}`;
}

export function cleanupChatSession(key: string, expectedOwner?: ChatSessionOwner): Promise<void> {
  const cs = chatSessions.get(key);
  if (expectedOwner && cs && cs.owner !== expectedOwner) return Promise.resolve();

  const pending = pendingChatCleanups.get(key);
  if (pending) {
    if (expectedOwner && pending.owner !== expectedOwner) {
      if (!cs) return Promise.resolve();
      return pending.promise.then(() => cleanupChatSession(key, expectedOwner));
    }
    if (!expectedOwner && cs && pending.owner !== cs.owner) {
      return pending.promise.then(() => cleanupChatSession(key));
    }
    return pending.promise;
  }

  if (!cs) return Promise.resolve();
  if (expectedOwner && cs.owner !== expectedOwner) return Promise.resolve();

  // Remove the entry before awaiting async extension cleanup. A failed query
  // must never leave its disposed/replaced session addressable by steer,
  // follow-up, or abort requests.
  if (expectedOwner) {
    if (!removeSessionIfOwner(chatSessionOwners, chatSessions, key, expectedOwner)) {
      return Promise.resolve();
    }
  } else {
    chatSessions.delete(key);
  }
  if (chatSessionOwners.get(key) === cs.owner) chatSessionOwners.delete(key);

  const cleanup = Promise.resolve().then(async () => {
    clearTimeout(cs.idleTimer);
    try { cs.unsubPersistent(); } catch {}
    try { if (cs.unsubHook) cs.unsubHook(); } catch {}
    await disposeBridgeSession(cs.session);
  });
  pendingChatCleanups.set(key, { owner: cs.owner, promise: cleanup });
  void cleanup.then(
    () => {
      if (pendingChatCleanups.get(key)?.promise === cleanup) pendingChatCleanups.delete(key);
    },
    () => {
      if (pendingChatCleanups.get(key)?.promise === cleanup) pendingChatCleanups.delete(key);
    },
  );
  return cleanup;
}

function startIdleTimer(cs: ChatSessionState, key: string): void {
  clearTimeout(cs.idleTimer);
  cs.idleTimer = setTimeout(async () => {
    log(`idle timeout: cleaning up session ${cs.sessionId} for chat ${key}`);
    await cleanupChatSession(key, cs.owner);
  }, 30 * 60 * 1000); // 30 minutes
}

function rememberSession(id: string, lookup: SessionLookup): void {
  // Touch on update so re-resumed sessions stay warm.
  if (sessionByID.has(id)) sessionByID.delete(id);
  sessionByID.set(id, lookup);
  while (sessionByID.size > MAX_SESSION_CACHE) {
    const oldest = sessionByID.keys().next().value;
    if (oldest === undefined) break;
    sessionByID.delete(oldest);
  }
}

// ── Helpers ──────────────────────────────────────────────────────────────────

// Runtime data crossing the Bridge boundary is untrusted even when its
// TypeScript type came from the SDK. Keep every emitted/logged value bounded,
// control-safe and redacted before truncation. These limits are deliberately
// small because the Go side also maintains a per-request byte budget.
const MAX_BRIDGE_LOG_RUNES = 2048;
const MAX_REQUEST_ID_RUNES = 128;
const MAX_TELEMETRY_LABEL_RUNES = 128;
const MAX_EVENT_TEXT_RUNES = 16 * 1024;
// Structured result payloads (list-models, get-session-history, stats) are
// JSON the Go side must parse whole; the 16K text cap would cut them mid-
// JSON. Daemon catalogs with cloud provider keys exceed 48KB, so allow up
// to 256K runes for result content, still bounded well below the 320KB
// serialized-event cap so the fallback path stays reachable.
const MAX_RESULT_CONTENT_RUNES = 256 * 1024;
const MAX_EVENT_VALUE_RUNES = 2048;
// Serialized-event ceiling. Must stay above the largest legitimate event:
// a full model catalog summary approaches ~64KB, so keep ~5x headroom while
// bounding one NDJSON line far below the Go reader's 10MB scanner limit.
const MAX_OUT_EVENT_BYTES = 320 * 1024;
const MAX_BRIDGE_REQUEST_BYTES = 256 * 1024;
const MAX_TOOL_INPUT_DEPTH = 3;
const MAX_TOOL_INPUT_KEYS = 32;
const MAX_TOOL_INPUT_ITEMS = 16;
const MAX_COUNTER_VALUE = 100_000_000;
const MAX_DURATION_MS = 24 * 60 * 60 * 1000;

function truncateBridgeRunes(value: string, maxRunes: number): string {
  if (maxRunes <= 0) return "";
  const runes = Array.from(value);
  return runes.length <= maxRunes ? value : runes.slice(0, maxRunes).join("");
}

function removeBridgeControls(value: string): string {
  return Array.from(value)
    .filter((r) => {
      const code = r.codePointAt(0) ?? 0;
      // Preserve whitespace controls (\t=0x09, \n=0x0a, \r=0x0d): removing
      // them collapses a long reply into a run-on block in Telegram.
      if (code === 0x09 || code === 0x0a || code === 0x0d) return true;
      return code >= 0x20 && code !== 0x7f && (code < 0x80 || code > 0x9f);
    })
    .join("");
}

// Redaction intentionally precedes control cleanup and truncation. A secret
// that crosses a truncation boundary must be replaced while still complete.
export function sanitizeBridgeText(value: unknown, maxRunes: number): string {
  const raw = typeof value === "string" ? value : String(value ?? "");
  return truncateBridgeRunes(removeBridgeControls(redactSDKError(raw)), maxRunes);
}

function safeRequestID(value: unknown): string {
  if (typeof value !== "string" || value.length === 0 || value.length > MAX_REQUEST_ID_RUNES) return "";
  return /^[A-Za-z0-9][A-Za-z0-9._:-]*$/.test(value) ? value : "";
}

const BRIDGE_COMMANDS = new Set([
  "query",
  "ping",
  "cancel",
  "list-models",
  "steer",
  "follow-up",
  "abort",
  "get-state",
  "get-session-stats",
  "get-session-history",
  "compact-session",
  "rotate-session",
]);

export type BridgeRequestValidation =
  | { ok: true; request: Request }
  | { ok: false; error: string };

/**
 * Validate the wire schema before any SDK/session work. Missing or malformed
 * request IDs fail closed; accepting them as the empty correlation key would
 * merge unrelated streams and make cancellation target the wrong operation.
 */
export function validateBridgeRequest(value: unknown): BridgeRequestValidation {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    return { ok: false, error: "request must be an object" };
  }
  const raw = value as Record<string, unknown>;
  const requestID = safeRequestID(raw.request_id);
  if (!requestID) return { ok: false, error: "missing or invalid 'request_id'" };
  if (typeof raw.command !== "string" || !BRIDGE_COMMANDS.has(raw.command)) {
    return { ok: false, error: "missing or invalid 'command' field" };
  }
  if (raw.target_request_id !== undefined && !safeRequestID(raw.target_request_id)) {
    return { ok: false, error: "invalid 'target_request_id'" };
  }
  if (raw.prompt !== undefined && typeof raw.prompt !== "string") {
    return { ok: false, error: "'prompt' must be a string" };
  }
  if (raw.options !== undefined &&
      (typeof raw.options !== "object" || raw.options === null || Array.isArray(raw.options))) {
    return { ok: false, error: "'options' must be an object" };
  }
  if (raw.refresh !== undefined && typeof raw.refresh !== "boolean") {
    return { ok: false, error: "'refresh' must be a boolean" };
  }

  const command = raw.command;
  if ((command === "query" || command === "steer" || command === "follow-up") &&
      (typeof raw.prompt !== "string" || raw.prompt.length === 0)) {
    return { ok: false, error: `missing 'prompt' field for ${command} command` };
  }
  if (!safeRequestID(raw.target_request_id) && ["cancel", "abort"].includes(command)) {
    return { ok: false, error: `missing or invalid 'target_request_id' for ${command} command` };
  }
  return {
    ok: true,
    request: { ...(raw as Omit<Request, "command" | "request_id">), command, request_id: requestID } as Request,
  };
}

function toolCallKey(value: unknown): string | undefined {
  if (value === null || value === undefined) return undefined;
  if (typeof value === "string") return `s:${sanitizeBridgeText(value, MAX_TELEMETRY_LABEL_RUNES)}`;
  if (typeof value === "number" || typeof value === "boolean" || typeof value === "bigint") {
    return `${typeof value}:${String(value)}`;
  }
  // Tool IDs are opaque scalar SDK values. Never stringify an arbitrary
  // object/function here: Object/JSON serialization can allocate unbounded
  // memory before the event-size cap gets a chance to run.
  return "opaque_tool_id";
}

function safeToolCallID(value: unknown): string {
  // The SDK's opaque ID remains request-local only. A short digest gives the
  // Go timeline a stable pair identifier without exposing the raw SDK value.
  const digest = createHash("sha256").update(toolCallKey(value) ?? "missing_tool_id").digest("hex").slice(0, 20);
  return `tool-${digest}`;
}

function safeLabel(value: unknown, fallback: string): string {
  const label = sanitizeBridgeText(value, MAX_TELEMETRY_LABEL_RUNES).trim();
  return label || fallback;
}

function boundedCounter(value: unknown): number | undefined {
  if (typeof value !== "number" || !Number.isFinite(value) || !Number.isSafeInteger(value)) return undefined;
  if (value < 0) return 0;
  return Math.min(value, MAX_COUNTER_VALUE);
}

export interface SessionUsageSnapshot {
  input: number;
  output: number;
  assistantMessages: number;
}

export interface ExecutionMetrics {
  version: 1;
  input_tokens: number;
  output_tokens: number;
  turns: number;
}

interface SessionStatsLike {
  tokens?: { input?: unknown; output?: unknown } | null;
  assistantMessages?: unknown;
}

function nonNegativeFiniteNumber(value: unknown): value is number {
  return typeof value === "number" && Number.isFinite(value) && value >= 0;
}

// snapshotSessionUsage captures the cumulative PI SDK session counters that
// feed per-execution metrics. input/output exclude cacheRead/cacheWrite.
// Any non-finite or negative counter makes the snapshot untrustworthy.
export function snapshotSessionUsage(
  stats: SessionStatsLike | null | undefined,
): SessionUsageSnapshot | undefined {
  if (!stats || typeof stats !== "object") return undefined;
  const tokens = stats.tokens;
  if (!tokens || typeof tokens !== "object") return undefined;
  if (
    !nonNegativeFiniteNumber(tokens.input) ||
    !nonNegativeFiniteNumber(tokens.output) ||
    !nonNegativeFiniteNumber(stats.assistantMessages)
  ) {
    return undefined;
  }
  return {
    input: tokens.input,
    output: tokens.output,
    assistantMessages: stats.assistantMessages,
  };
}

// executionMetricsForRequest turns before/after session snapshots into the
// verified consumption of this request. A resumed session carries prior
// consumption in its cumulative counters; only the non-negative delta is
// attributed. Missing snapshots or a negative delta (counter reset) yield
// undefined so the consumer records unknown instead of estimating.
export function executionMetricsForRequest(
  before: SessionUsageSnapshot | null | undefined,
  after: SessionUsageSnapshot | null | undefined,
  turnCount: number,
): ExecutionMetrics | undefined {
  if (!before || !after) return undefined;
  const inputDelta = after.input - before.input;
  const outputDelta = after.output - before.output;
  const assistantDelta = after.assistantMessages - before.assistantMessages;
  if (
    !Number.isFinite(inputDelta) ||
    !Number.isFinite(outputDelta) ||
    !Number.isFinite(assistantDelta) ||
    inputDelta < 0 ||
    outputDelta < 0 ||
    assistantDelta < 0
  ) {
    return undefined;
  }
  const rawTurns = turnCount > 0 ? turnCount : assistantDelta;
  if (!Number.isFinite(rawTurns) || rawTurns < 0) return undefined;
  return {
    version: 1,
    input_tokens: Math.min(Math.trunc(inputDelta), MAX_COUNTER_VALUE),
    output_tokens: Math.min(Math.trunc(outputDelta), MAX_COUNTER_VALUE),
    turns: Math.min(Math.trunc(rawTurns), MAX_COUNTER_VALUE),
  };
}

function boundedDuration(value: unknown): number | undefined {
  if (typeof value !== "number" || !Number.isFinite(value) || !Number.isSafeInteger(value)) return undefined;
  if (value < 0 || value > MAX_DURATION_MS) return undefined;
  return value;
}

// Clamps an already-computed elapsed time into [0, MAX_DURATION_MS]. Used by
// the tool-aware health monitor, where a clock regression must never produce a
// negative or unbounded elapsed_ms on the wire.
function boundedElapsedMs(value: number): number {
  if (!Number.isFinite(value) || value < 0) return 0;
  return Math.min(Math.round(value), MAX_DURATION_MS);
}

function sanitizeToolInput(value: unknown, depth = 0): unknown {
  if (depth >= MAX_TOOL_INPUT_DEPTH) return "[input_depth_limit]";
  if (value === null || typeof value === "boolean") return value;
  if (typeof value === "number") return Number.isFinite(value) ? value : "[invalid_number]";
  if (typeof value === "string") return sanitizeBridgeText(value, MAX_EVENT_VALUE_RUNES);
  if (Array.isArray(value)) {
    return value.slice(0, MAX_TOOL_INPUT_ITEMS).map((item) => sanitizeToolInput(item, depth + 1));
  }
  if (typeof value === "object") {
    const out: Record<string, unknown> = {};
    let count = 0;
    for (const key in value as Record<string, unknown>) {
      if (!Object.prototype.hasOwnProperty.call(value, key)) continue;
      if (count++ >= MAX_TOOL_INPUT_KEYS) break;
      const item = (value as Record<string, unknown>)[key];
      const safeKey = sanitizeBridgeText(key, MAX_TELEMETRY_LABEL_RUNES);
      if (safeKey) out[safeKey] = sanitizeToolInput(item, depth + 1);
    }
    return out;
  }
  return "[unsupported_input]";
}

function sanitizeOutValue(value: unknown, depth = 0): unknown {
  if (depth >= 3) return "[value_depth_limit]";
  if (typeof value === "string") return sanitizeBridgeText(value, MAX_EVENT_VALUE_RUNES);
  if (value === null || typeof value === "boolean") return value;
  if (typeof value === "number") return Number.isFinite(value) ? value : 0;
  if (Array.isArray(value)) {
    return value.slice(0, MAX_TOOL_INPUT_ITEMS).map((item) => sanitizeOutValue(item, depth + 1));
  }
  if (typeof value === "object") {
    const out: Record<string, unknown> = {};
    let count = 0;
    for (const key in value as Record<string, unknown>) {
      if (!Object.prototype.hasOwnProperty.call(value, key)) continue;
      if (count++ >= MAX_TOOL_INPUT_KEYS) break;
      const item = (value as Record<string, unknown>)[key];
      const safeKey = sanitizeBridgeText(key, MAX_TELEMETRY_LABEL_RUNES);
      if (safeKey) out[safeKey] = sanitizeOutValue(item, depth + 1);
    }
    return out;
  }
  return "[unsupported_value]";
}

function sanitizeOutEvent(obj: OutEvent): OutEvent {
  const event = safeLabel(obj.event, "unknown");
  const out: OutEvent = { event };
  const requestID = safeRequestID(obj.request_id);
  if (requestID) out.request_id = requestID;

  let fieldCount = 0;
  for (const key in obj) {
    if (!Object.prototype.hasOwnProperty.call(obj, key)) continue;
    const value = obj[key];
    if (key === "event" || key === "request_id" || key === "timestamp") continue;
    if (fieldCount++ >= MAX_TOOL_INPUT_KEYS) break;
    if (key === "content" || key === "text" || key === "message") {
      // Structured result payloads (list-models, get-session-history) are
      // JSON that must stay parseable end-to-end; give them a larger cap so
      // the 16K text limit cannot cut them mid-JSON.
      const limit = event === "result" && key === "content" ? MAX_RESULT_CONTENT_RUNES : MAX_EVENT_TEXT_RUNES;
      out[key] = sanitizeBridgeText(value, limit);
    } else if (key === "input") {
      out[key] = sanitizeToolInput(value);
    } else if (key === "name" || key === "tool_name") {
      out[key] = safeLabel(value, "tool");
    } else if (key === "id" || key === "tool_call_id") {
      out[key] = safeToolCallID(value);
    } else if (key === "error") {
      out[key] = safeLabel(value, "unknown");
    } else if (key === "reason") {
      out[key] = compactionReason(value);
    } else if (key === "source") {
      out[key] = value === "bridge_health" ? "bridge_health" : "unknown";
    } else if (key === "severity") {
      out[key] = value === "warning" || value === "urgent" ? value : "unknown";
    } else if (key === "error_class") {
      out[key] = value === "compaction_error" ? value : "unknown";
    } else if (key === "follow_up_status") {
      // Typed follow-up outcome (AUR-002). Only the allowlist crosses the
      // wire; anything else is dropped so prose alone can never confirm.
      if (value === "queued" || value === "no_active_session") out[key] = value;
    } else if (key === "code") {
      // Structured error code (AUR-003). Only session_resume_missing is
      // defined; anything else is dropped.
      if (value === SESSION_RESUME_MISSING) out[key] = value;
    } else {
      out[key] = sanitizeOutValue(value);
    }
  }
  return out;
}

function serializedByteLength(value: string): number {
  return Buffer.byteLength(value, "utf8");
}

/**
 * Bounds aggregate Bridge stdout pressure, not just one event. A malicious
 * or malfunctioning SDK can otherwise fill Node's stdout buffer with many
 * individually-valid events while several requests are active. Non-terminal
 * events are dropped once either the per-stream or aggregate emission budget
 * is exhausted; every stream retains a reserved terminal delivery path.
 */
export class StdoutEmissionBudget {
  private readonly streams = new Map<string, { bytes: number; owner: symbol }>();
  private aggregateBytes = 0;
  private backpressured = false;
  private pendingBytes = 0;
  private drainAttached = false;

  constructor(
    private readonly maxActiveStreams = 32,
    private readonly maxAggregateBytes = 2 * 1024 * 1024,
    private readonly maxPerStreamBytes = 512 * 1024,
    private readonly reservedTerminalBytes = MAX_OUT_EVENT_BYTES,
  ) {}

  register(requestID: string): boolean {
    if (this.streams.has(requestID)) return true;
    if (this.streams.size >= this.maxActiveStreams) return false;
    this.streams.set(requestID, { bytes: 0, owner: Symbol(requestID) });
    return true;
  }

  begin(requestID: string): symbol | undefined {
    const current = this.streams.get(requestID);
    if (current !== undefined) this.aggregateBytes = Math.max(0, this.aggregateBytes - current.bytes);
    else if (this.streams.size >= this.maxActiveStreams) return undefined;
    const owner = Symbol(requestID);
    this.streams.set(requestID, { bytes: 0, owner });
    return owner;
  }

  private release(requestID: string): void {
    const entry = this.streams.get(requestID);
    if (entry === undefined) return;
    this.streams.delete(requestID);
    this.aggregateBytes = Math.max(0, this.aggregateBytes - entry.bytes);
  }

  private markBackpressure(bytes: number): void {
    this.backpressured = true;
    this.pendingBytes += bytes;
    if (this.drainAttached) return;
    this.drainAttached = true;
    process.stdout.once("drain", () => {
      this.pendingBytes = 0;
      this.backpressured = false;
      this.drainAttached = false;
    });
  }

  /** Write one already-serialized line, returning false when a non-terminal
   * event was bounded/dropped. Terminal events always use the reserved path. */
  write(line: string, requestID: string, terminal: boolean): boolean {
    const bytes = serializedByteLength(line);
    if (bytes > MAX_OUT_EVENT_BYTES) return false;

    if (!terminal) {
      const entry = this.streams.get(requestID);
      if (entry === undefined || this.backpressured) return false;
      if (entry.bytes + bytes > this.maxPerStreamBytes) return false;
      if (this.aggregateBytes + bytes > this.maxAggregateBytes - this.reservedTerminalBytes) return false;
      entry.bytes += bytes;
      this.aggregateBytes += bytes;
    }

    try {
      const accepted = process.stdout.write(line);
      if (!accepted) this.markBackpressure(bytes);
      if (terminal) this.release(requestID);
      return true;
    } catch {
      const entry = this.streams.get(requestID);
      if (!terminal && entry !== undefined) {
        entry.bytes = Math.max(0, entry.bytes - bytes);
        this.aggregateBytes = Math.max(0, this.aggregateBytes - bytes);
      }
      return false;
    }
  }

  finish(requestID: string): void {
    this.release(requestID);
  }

  finishOwned(requestID: string, owner: symbol): void {
    if (this.streams.get(requestID)?.owner !== owner) return;
    this.release(requestID);
  }

  activeStreamCount(): number {
    return this.streams.size;
  }
}

const stdoutEmissionBudget = new StdoutEmissionBudget();

// Serialize an NDJSON out-event, always stamping it with an ISO-8601
// timestamp. The timestamp is the correlation source for Bridge -> pipeline ->
// runlog; Go keeps it as raw correlation metadata only (see
// internal/bridge/events.go Timestamp field).
export function serializeOutEvent(obj: OutEvent): string {
  const sanitized = sanitizeOutEvent(obj);
  const candidate = JSON.stringify({ ...sanitized, timestamp: new Date().toISOString() });
  if (serializedByteLength(candidate) <= MAX_OUT_EVENT_BYTES) return candidate;

  // Preserve the event envelope and terminal payload class even when an SDK
  // supplies an unexpectedly large object. Non-terminal payloads are dropped
  // explicitly; the event itself remains countable and routable.
  const fallback: OutEvent = {
    event: sanitized.event,
    ...(sanitized.request_id ? { request_id: sanitized.request_id } : {}),
    timestamp: new Date().toISOString(),
    payload_truncated: true,
  };
  if (sanitized.event === "result" && typeof sanitized.content === "string") {
    fallback.content = truncateBridgeRunes(sanitized.content, 4096);
  } else if (sanitized.event === "error" && typeof sanitized.message === "string") {
    fallback.message = truncateBridgeRunes(sanitized.message, 2048);
  }
  return JSON.stringify(fallback);
}

function emit(obj: OutEvent): void {
  const line = serializeOutEvent(obj) + "\n";
  const requestID = safeRequestID(obj.request_id) || "__untracked__";
  const terminal = obj.event === "result" || obj.event === "error" || obj.event === "pong";
  if (!terminal && stdoutEmissionBudget.activeStreamCount() === 0) {
    // Untracked internal diagnostics are not a stream and are allowed to use
    // the terminal-reserved path only; suppressing them avoids amplification.
    return;
  }
  if (!stdoutEmissionBudget.write(line, requestID, terminal)) {
    if (!terminal) redactedLog(`stdout emission budget dropped event=${safeLabel(obj.event, "unknown")}`);
  }
}

// Every operational log line carries an ISO-8601 timestamp so the bridge's
// own diagnostics are always time-correlatable with the NDJSON stream.
export function formatLogLine(msg: string): string {
  return `[${new Date().toISOString()}] [bridge] ${sanitizeBridgeText(msg, MAX_BRIDGE_LOG_RUNES)}`;
}

function log(msg: string): void {
  process.stderr.write(formatLogLine(msg) + "\n");
}

/**
 * Pairs tool_execution_start/end timestamps so tool_result can carry a
 * duration_ms without ever adding command, args, or raw result telemetry.
 *
 * `end()` returns the duration in ms only when a matching start was observed;
 * undefined means "no reliable pair" (duration_ms is simply omitted then).
 * The map is bounded: starts are pruned oldest-first once the cap is hit and
 * any entry older than maxAgeMs is dropped so a leaked start cannot inflate
 * the map forever.
 *
 * `inflight()` exposes the oldest still-open tool so the health monitor can
 * distinguish "tool running" from "model silent". Only the bounded safe label
 * is retained — never the command, args or result.
 */
export class ToolDurationTracker {
  private readonly starts = new Map<
    string,
    { safeID: string; label: string; startedAt: number }
  >();

  constructor(
    private readonly maxEntries = 512,
    private readonly maxAgeMs = 2 * 60 * 60 * 1000,
  ) {}

  start(toolCallId: unknown, now = Date.now(), label = "tool"): string {
    const key = toolCallKey(toolCallId);
    const safeID = safeToolCallID(toolCallId);
    if (key === undefined) return safeID;
    if (!this.starts.has(key) && this.starts.size >= this.maxEntries) {
      // Prune oldest inserted entries (Map preserves insertion order).
      const oldest = this.starts.keys().next().value as string | undefined;
      if (oldest !== undefined) this.starts.delete(oldest);
    }
    this.starts.set(key, { safeID, label: safeLabel(label, "tool"), startedAt: now });
    return safeID;
  }

  /**
   * Returns the tool that has been open the longest (largest elapsed), or null
   * when nothing is in flight. Clock regressions skip the entry rather than
   * reporting a negative elapsed.
   */
  inflight(now = Date.now()): InflightTool | null {
    let oldest: InflightTool | null = null;
    for (const started of this.starts.values()) {
      if (now < started.startedAt) continue;
      const elapsedMs = now - started.startedAt;
      if (oldest === null || elapsedMs > oldest.elapsedMs) {
        oldest = { toolCallID: started.safeID, name: started.label, elapsedMs };
      }
    }
    return oldest;
  }

  end(toolCallId: unknown, now = Date.now()): number | undefined {
    return this.endWithID(toolCallId, now)?.durationMs;
  }

  endWithID(
    toolCallId: unknown,
    now = Date.now(),
  ): { toolCallID: string; durationMs: number } | undefined {
    const key = toolCallKey(toolCallId);
    if (key === undefined) return undefined;
    const started = this.starts.get(key);
    if (started === undefined) return undefined;
    this.starts.delete(key);
    if (now < started.startedAt) return undefined; // clock moved backwards: no reliable pair
    return { toolCallID: started.safeID, durationMs: now - started.startedAt };
  }

  prune(now = Date.now()): void {
    for (const [id, started] of this.starts) {
      if (now - started.startedAt > this.maxAgeMs) this.starts.delete(id);
    }
  }

  /**
   * Drops ALL tracked starts. Called at request teardown (finally) and when
   * the persistent subscription is unsubscribed so no tool-duration state is
   * retained by chatSessions after the request, and leaked starts can never
   * cross into a later request on the same session.
   */
  clear(): void {
    this.starts.clear();
  }
}

/**
 * Bounded compaction reason enum. The raw SDK reason string is free text and
 * must never be emitted or persisted: only the normalized enum value leaves
 * the bridge, with an explicit `unknown` fallback.
 */
export function compactionReason(
  raw: unknown,
): "manual" | "automatic" | "unknown" {
  if (typeof raw !== "string" || !raw) return "unknown";
  switch (raw.trim().toLowerCase()) {
    case "manual":
    case "user":
      return "manual";
    case "auto":
    case "automatic":
    case "system":
    case "context":
    case "context_window":
    case "threshold":
    case "overflow":
      return "automatic";
    default:
      return "unknown";
  }
}

/**
 * Elapsed time from a request-local start marker, or undefined when the
 * marker is missing or the wall clock moved backwards. Never negative.
 * Compaction/tool durations are measured against request-local markers, so
 * concurrent requests can never share or corrupt each other's timers.
 */

/**
 * Bounded compaction_end payload emitted to the NDJSON stream. Only static
 * enum values leave the bridge: reason is normalized, error_class is the
 * compaction_error enum, and the raw SDK error message is never included.
 * duration_measured=true is the authoritative presence marker — present even
 * when the measured duration is 0ms; a duration_ms without the marker is
 * never emitted.
 */
export interface CompactionEndPayload {
  event: "compaction_end";
  reason: "manual" | "automatic" | "unknown";
  tokens_before: number;
  success: boolean;
  error_class?: "compaction_error";
  tokens_after?: number;
  delta_tokens?: number;
  duration_measured?: true;
  duration_ms?: number;
  [key: string]: unknown;
}

/**
 * Builds the bounded compaction_end payload shared by the streaming,
 * subscription and terminal paths so the telemetry contract (static
 * error_class, explicit negative/zero deltas, duration_measured presence)
 * is identical everywhere.
 */
export function compactionEndPayload(args: {
  reason: "manual" | "automatic" | "unknown";
  tokensBefore: number;
  success: boolean;
  errored: boolean;
  tokensAfter?: number;
  durationMs?: number;
}): CompactionEndPayload {
  const tokensBefore = boundedCounter(args.tokensBefore) ?? 0;
  const tokensAfter = boundedCounter(args.tokensAfter);
  const durationMs = boundedDuration(args.durationMs);
  return {
    event: "compaction_end",
    reason: args.reason,
    tokens_before: tokensBefore,
    success: args.success,
    // Static enum value only — raw errorMessage never leaves the bridge.
    ...(args.errored ? { error_class: "compaction_error" as const } : {}),
    // tokens_after/delta_tokens are only present when the SDK measured
    // them; a negative delta means the context was reduced (effective) and
    // stays observable so a regression is never silently marked as success.
    ...(tokensAfter !== undefined
      ? { tokens_after: tokensAfter, delta_tokens: tokensAfter - tokensBefore }
      : {}),
    // duration_measured=true is the authoritative presence marker — present
    // even when the measured duration is 0ms.
    ...(durationMs !== undefined
      ? { duration_measured: true as const, duration_ms: durationMs }
      : {}),
  };
}
export function measuredElapsed(
  startedAt: number | undefined,
  now = Date.now(),
): number | undefined {
  if (startedAt === undefined) return undefined;
  const elapsed = now - startedAt;
  return elapsed >= 0 ? elapsed : undefined;
}

// Tool-aware health thresholds. A tool in flight means the silence belongs to
// the tool, not the model: the bridge emits tool_running (progress) and never
// stall/steer. tool_slow is an honest, once-per-tool warning for a command
// that genuinely runs long.
const TOOL_SLOW_WARN_MS = 10 * 60 * 1000;
// HEALTH_TICK_MS is the health-monitor cadence: stall/steer thresholds are
// evaluated, tool_running and provider_wait are emitted, at this rate.
const HEALTH_TICK_MS = 15_000;
// Provider wait: the window between a turn starting and its first streamed
// chunk. The provider is prefilling the prompt, which is legitimate work — on
// a local model it dominates latency (observed at ~500 tok/s: 52s for a 28k
// context, 185s for 92k, ~4min on a 366k-token session). Silence in this
// window is the provider's, never the model's, so it is reported as progress
// and can never escalate to stall/steer.
const PROVIDER_WAIT_TICK_MS = 15_000;

/** Oldest still-open tool, as reported by ToolDurationTracker.inflight(). */
export interface InflightTool {
  toolCallID: string;
  name: string;
  elapsedMs: number;
}

export interface HealthDecisionInput {
  silentMs: number;
  inflight: InflightTool | null;
  /**
   * True while the current turn has not produced its first streamed chunk yet
   * (no assistant delta, no tool call). The request is in flight at the
   * provider; the silence is prefill, not a stalled model.
   */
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
 *
 * While a tool is executing, the absence of SDK events is expected: emit
 * `toolRunning` (progress) and never `stall`/`steer`, which would tell the
 * model to stop a legitimate command. `toolSlow` fires once per tool beyond
 * TOOL_SLOW_WARN_MS.
 *
 * While the provider owes us the first chunk of the current turn, the silence
 * is prefill: emit `providerWaitMs` (progress) and never `stall`/`steer`.
 * Steering cannot help there — the SDK only drains steering messages at the
 * next turn, so the steer would arrive *after* the answer (observed live on
 * 2026-09-11: an urgent "stop your current activity" steer landed right after
 * a successful memory write and bought a duplicate assistant turn).
 *
 * Before the provider's first chunk the historical stall/steer ladder is
 * preserved.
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
 * Pure stall-detection decision for the health monitor when no tool is in
 * flight and the provider already produced its first chunk. Kept as the narrow
 * projection for callers/tests that do not track tool or provider state;
 * delegates to healthDecisionFor so thresholds have one source.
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

// Redact common credential patterns from log/error messages to prevent leaking
// sensitive content (API keys, tokens, auth headers, private keys) through logs.
export function redactSDKError(msg: string): string {
  return msg
    // API keys: sk-*, pk-*, sk-ant-*, sk-proj-*
    .replace(/\bsk-[A-Za-z0-9]{20,}/g, "[API_KEY_REDACTED]")
    .replace(/\bpk-[A-Za-z0-9]{20,}/g, "[API_KEY_REDACTED]")
    .replace(/\bsk-ant-[A-Za-z0-9]{20,}/g, "[API_KEY_REDACTED]")
    .replace(/\bsk-proj-[A-Za-z0-9]{20,}/g, "[API_KEY_REDACTED]")
    // Stripe keys
    .replace(/\bsk_live_[A-Za-z0-9]+/g, "[STRIPE_KEY_REDACTED]")
    .replace(/\bsk_test_[A-Za-z0-9]+/g, "[STRIPE_KEY_REDACTED]")
    // AWS keys
    .replace(/\bAKIA[A-Z0-9]{16}/g, "[AWS_KEY_REDACTED]")
    // GCP keys
    .replace(/\bAIza[0-9A-Za-z_-]{35}/g, "[GCP_KEY_REDACTED]")
    // GitHub tokens
    .replace(/\bghp_[A-Za-z0-9]{36}/g, "[GH_TOKEN_REDACTED]")
    .replace(/\bgho_[A-Za-z0-9]{36}/g, "[GH_TOKEN_REDACTED]")
    .replace(/\bghu_[A-Za-z0-9]{36}/g, "[GH_TOKEN_REDACTED]")
    .replace(/\bghs_[A-Za-z0-9]{36}/g, "[GH_TOKEN_REDACTED]")
    .replace(/\bghr_[A-Za-z0-9]{36}/g, "[GH_TOKEN_REDACTED]")
    .replace(/\bgithub_pat_[0-9A-Za-z_-]+/g, "[GH_PAT_REDACTED]")
    // JWT tokens
    .replace(/\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]+/g, "[JWT_REDACTED]")
    // Private key blocks (multiline)
    .replace(/-----BEGIN (OPENSSH |RSA |DSA |EC |PGP )?PRIVATE KEY-----[\s\S]*?-----END (OPENSSH |RSA |DSA |EC |PGP )?PRIVATE KEY-----/g, "[PRIVATE_KEY_BLOCK_REDACTED]")
    // Bearer/Basic auth tokens in headers
    .replace(/(Authorization:\s*(?:Bearer|Basic)\s+)\S+/gi, "$1[REDACTED]")
    // XAI keys
    .replace(/\bxai-[A-Za-z0-9]{20,}/g, "[XAI_KEY_REDACTED]")
    // GitLab tokens
    .replace(/\bglpat-[A-Za-z0-9_-]{20,}/g, "[GL_TOKEN_REDACTED]")
    // HuggingFace tokens
    .replace(/\bhf_[A-Za-z0-9]{20,}/g, "[HF_TOKEN_REDACTED]")
    // NPM tokens
    .replace(/\bnpm_[A-Za-z0-9]{36}/g, "[NPM_TOKEN_REDACTED]")
    // Slack tokens
    .replace(/\bxox[bpasa]-[A-Za-z0-9-]{20,}/g, "[SLACK_TOKEN_REDACTED]")
    .replace(/\bxapp-[A-Za-z0-9-]{20,}/g, "[SLACK_TOKEN_REDACTED]");
}

function redactedLog(msg: string): void {
  log(redactSDKError(msg));
}

// Detect billing/credit errors from the PI SDK so we can surface clear messages
// and avoid contaminating session suspect counters.
function isBillingError(msg: string): boolean {
  const lower = msg.toLowerCase();
  return lower.includes("insufficient balance")
    || lower.includes("insufficient credits")
    || (lower.includes("401") && lower.includes("billing"))
    || lower.includes("billing error");
}

// Redact then truncate: ensures secrets in the command excerpt are always
// redacted BEFORE slicing, so a secret straddling the truncation boundary
// isn't sliced in half and leaked (see redaction-before-truncation.md).
export function redactedCommandExcerpt(command: string, maxLen: number): string {
  const redacted = redactSDKError(command);
  if (redacted.length <= maxLen) return redacted;
  return redacted.slice(0, maxLen) + "...";
}

// Redact sensitive file/directory path references from audit text fields
// so that credential locations are not leaked in persisted output.
// Applied AFTER redactSDKError so token patterns are already removed.
export function redactAuditPath(text: string): string {
  return text
    // .env files (as path component, e.g. /path/.env, ~/.env, .env.local)
    .replace(/(?:^|[/~])\.env(?:\b|\/|$)/g, "[SENSITIVE_PATH_REDACTED]")
    // .ssh/ directory paths
    .replace(/(?:^|[/~])\.ssh(?:\/|$)/g, "[SENSITIVE_PATH_REDACTED]")
    // .pi/ directory paths
    .replace(/(?:^|[/~])\.pi(?:\/|$)/g, "[SENSITIVE_PATH_REDACTED]")
    // .aurelia/config/ directory paths
    .replace(/(?:^|[/~])\.aurelia\/config(?:\/|$)/g, "[SENSITIVE_PATH_REDACTED]")
    // .notebooklm/ credential directory paths
    .replace(/(?:^|[/~])\.notebooklm(?:\/|$)/g, "[SENSITIVE_PATH_REDACTED]")
    // .git/config file paths
    .replace(/(?:^|[/~])\.git\/config(?:\b|\/|$)/g, "[SENSITIVE_PATH_REDACTED]");
}

function escapeUntrustedSummary(text: string): string {
  return redactSDKError(text)
    .replace(/<\/previous_session_summary_untrusted>/gi, "&lt;/previous_session_summary_untrusted&gt;")
    .replace(/<previous_session_summary_untrusted>/gi, "&lt;previous_session_summary_untrusted&gt;");
}

function piAgentDir(): string {
  return process.env.PI_CODING_AGENT_DIR || join(homedir(), ".pi", "agent");
}

function mapProvider(provider: string | undefined): string | undefined {
  if (!provider) return undefined;
  const normalized = provider.trim().toLowerCase();
  const aliases: Record<string, string> = {
    kimi: "kimi-coding",
    kilo: "opencode-go",
    alibaba: "opencode-go",
    google: "google",
    anthropic: "anthropic",
    openrouter: "openrouter",
    zai: "zai",
    ollama: "ollama",
  };
  return aliases[normalized] ?? normalized;
}

function mapModelForProvider(provider: string | undefined, model: string): string {
  const normalized = model.trim();
  if (provider === "kimi-coding" && (normalized === "k2.5" || normalized === "kimi-k2.5")) {
    return "kimi-for-coding";
  }
  return normalized;
}

function translateToolName(name: string): string {
  const normalized = name.trim();
  const toolMap: Record<string, string> = {
    Read: "read",
    Write: "write",
    Edit: "edit",
    Bash: "bash",
    Grep: "grep",
    Glob: "find",
    LS: "ls",
    List: "ls",
    WebSearch: "web_search",
    WebSearchPremium: "web_search_premium",
    WebFetch: "web_search",
  };
  return toolMap[normalized] ?? normalized.toLowerCase();
}

// Full list of PI SDK built-in tools for denylist-only mode.
const allBuiltinTools = [
  "read", "write", "edit", "bash", "grep", "find", "ls",
  "web_search", "web_search_premium",
];

// Extension utility tools registered by pi-* packages under
// ~/.pi/agent/npm/ — these aren't in PI SDK's native tool set but the
// agent should still have access to them whenever the profile grants
// any non-empty allowlist. Each entry is gated by the security hook
// in evaluateToolPolicy, so the `mcp` proxy and web helpers never
// bypass the policy engine.
//
//   mcp                — pi-mcp-adapter proxy; lazy-connects MCP
//                        servers from ~/.pi/agent/mcp.json on demand
//   code_search        — pi-web-access: code-host search (GitHub, etc.)
//   fetch_content      — pi-web-access: HTTP fetch with parsing
//   get_search_content — pi-web-access: structured web search results
//
// Returning these as a const tuple keeps the set greppable and lets
// tests assert on the exact membership.
const EXTENSION_UTILITY_TOOLS: readonly string[] = [
  "mcp",
  "code_search",
  "fetch_content",
  "get_search_content",
];

export interface RegisteredToolSession {
  getAllTools(): Array<{ name: string }>;
}

// Extension tools (pi-web-access, pi-mcp-adapter, ai-memory) register
// asynchronously after bindExtensions. Wait briefly for the allowed subset
// before the first turn so the model's tool list is not built from a partial
// registry. Missing tools are logged but do not fail the request.
export async function waitForRegisteredTools(
  session: RegisteredToolSession,
  expected: readonly string[],
  timeoutMs = 5000,
  pollMs = 50,
): Promise<string[]> {
  if (expected.length === 0) {
    return session.getAllTools().map((tool) => tool.name).sort();
  }
  const deadline = Date.now() + timeoutMs;
  let names = session.getAllTools().map((tool) => tool.name).sort();
  while (Date.now() < deadline) {
    if (expected.every((name) => names.includes(name))) return names;
    await new Promise((resolve) => setTimeout(resolve, pollMs));
    names = session.getAllTools().map((tool) => tool.name).sort();
  }
  return names;
}

export function translateAllowedTools(
  allowed: string[] | undefined,
  disallowed: string[] | undefined,
): string[] | undefined {
  const hasRestriction = (allowed && allowed.length > 0) || (disallowed && disallowed.length > 0);

  // Start with allowed list (or all built-ins if none specified)
  let result: string[] | undefined;
  if (allowed && allowed.length > 0) {
    result = [...new Set(allowed.map(translateToolName))];
  }

  // Apply denylist
  if (disallowed && disallowed.length > 0) {
    const denied = new Set(disallowed.map(translateToolName));
    if (result) {
      result = result.filter((t) => !denied.has(t));
    } else {
      // No allowlist: denylist means "all except these"
      result = allBuiltinTools.filter((t) => !denied.has(t));
    }
  }

  // Always merge in extension utility tools unless explicitly denied.
  // Without this, passing an allowlist to the PI SDK would filter out
  // the `mcp` proxy and the pi-web-access helpers, leaving the model
  // unable to call any MCP server or run a web search. Each call is
  // still gated by evaluateToolPolicy so security boundaries hold.
  if (result !== undefined) {
    const denied = new Set((disallowed ?? []).map(translateToolName));
    for (const ext of EXTENSION_UTILITY_TOOLS) {
      if (!denied.has(ext) && !result.includes(ext)) {
        result.push(ext);
      }
    }
  }

  if (!result || result.length === 0) {
    // If the user explicitly restricted tools and the result is empty,
    // return an empty array so the PI SDK receives no tools instead of
    // falling back to all defaults.
    return hasRestriction ? [] : undefined;
  }
  return result;
}

// ── Security Policy Evaluation ──────────────────────────────────────────────

export interface PolicyDecision {
  decision: "allow" | "block" | "rewrite";
  reason?: string;
  input?: Record<string, unknown>;
}

export interface AuditEntry {
  timestamp?: string;
  decision: string;
  tool_name: string;
  reason: string;
  chat_id?: number;
  thread_id?: number;
  agent_name?: string;
  profile: string;
  cwd: string;
  redacted: boolean;
}

export const DEFAULT_SENSITIVE_PATTERNS = [
  ".env", ".env.*", "*.pem", "*.key",
  "id_rsa", "id_ed25519",
  "config.json", "credentials.json", "*.credentials",
  "service-account*.json",
  ".ssh/*", ".pi/*", ".aurelia/config/*", ".notebooklm/*", ".git/config",
];

function matchesGlob(pattern: string, name: string): boolean {
  // Convert simple glob pattern to regex.
  const regexStr = "^" + pattern
    .replace(/\./g, "\\.")
    .replace(/\*/g, ".*")
    .replace(/\?/g, ".")
    + "$";
  try {
    return new RegExp(regexStr).test(name);
  } catch {
    return false;
  }
}

export function isSensitivePath(path: string, patterns: string[]): boolean {
  const clean = path.replace(/\\/g, "/");
  const parts = clean.split("/");
  const base = parts[parts.length - 1] || "";

  for (const pat of patterns) {
    if (matchesGlob(pat, base)) return true;
    if (matchesGlob(pat, clean)) return true;
  }

  // Check for known sensitive directories anywhere in the path.
  for (const dir of [".ssh", ".aurelia/config", ".notebooklm", ".pi"]) {
    if (clean.includes("/" + dir + "/") || clean.startsWith(dir + "/")) {
      return true;
    }
  }

  return false;
}

export function isDestructiveCommand(command: string): boolean {
  const lower = command.trim().toLowerCase();

  // rm -rf with absolute/system paths.
  if (/^rm\s+.*-rf/i.test(lower) || /^rm\s+.*-fr/i.test(lower)) {
    for (const bad of ["/ ", "/*", "/.", "~/", "/etc", "/usr", "/bin", "/lib", "/home", "/root", "/var"]) {
      if (lower.includes(bad)) return true;
    }
  }
  if (/rm\s+\//.test(lower) || /rm -rf \//.test(lower)) return true;

  // sudo (always blocked).
  if (/^sudo\s/.test(lower)) return true;

  // chmod -R on system paths.
  if (/chmod.*-r/i.test(lower)) {
    for (const bad of ["/ ", "/etc", "/usr", "/bin", "/lib"]) {
      if (lower.includes(bad)) return true;
    }
  }

  // chown -R.
  if (/chown.*-r/i.test(lower)) return true;

  // dd with of= (disk destroyer).
  if (/^dd\s/.test(lower) && /of=/.test(lower)) return true;

  // Fork bomb patterns.
  if (lower.includes(":(){") || lower.includes(":()")) return true;

  // mkfs, fdisk, parted.
  if (/^mkfs/.test(lower) || /^fdisk/.test(lower) || /^parted/.test(lower)) return true;

  return false;
}

export function isExfiltrationCommand(command: string): boolean {
  const lower = command.trim().toLowerCase();

  const hasNetworkTool = ["curl ", "wget ", "nc ", "ncat ", "scp ", "rsync "].some(
    (t) => lower.includes(t),
  );
  if (!hasNetworkTool) return false;

  const suspicious = [
    "$(cat ", "`cat `", "`env`", "$(env)",
    "<~", ".env", "id_rsa", "token", "secret", "password",
    "-d @", " --data @", "--data-raw", "--data-binary",
    "-F ", "--form ", "file=@",
    "| nc ", "| ncat ",
  ];
  return suspicious.some((s) => lower.includes(s));
}

export function matchesEnvAccess(command: string): boolean {
  const lower = command.trim().toLowerCase();
  if (/^env$/.test(lower) || /^printenv/.test(lower) || /^export($|\s)/.test(lower)) return true;
  if (lower.includes(".aurelia/config")) return true;
  if (lower.includes(".notebooklm")) return true;
  if (/echo\s+\$/.test(lower) || /echo \${/.test(lower)) return true;
  if (lower.includes("cat ~/.aurelia")) return true;
  return false;
}

// hasShellComposition checks for shell control operators that compose
// multiple commands (&&, ||, ;, |, backticks, $(, >, <, newlines).
// This prevents safe-command prefix bypasses like "git status && whoami"
// or "go test ./... ; curl evil.com".  Must be called BEFORE safe git/build
// /test allow decisions so composed-command attacks are denied even when
// the prefix matches an allowlist entry.
function hasShellComposition(command: string): boolean {
  const lower = command.trim().toLowerCase();
  // Only check the portion after the first word — we don't want to flag
  // make targets themselves, since isSafeMakeCommand handles them.
  if (/^make(\s|$)/.test(lower)) return false; // handled by isSafeMakeCommand
  if (lower.includes("&&")) return true;
  if (lower.includes("||")) return true;
  if (lower.includes(";")) return true;
  if (lower.includes("|")) return true;
  if (lower.includes("`")) return true;
  if (lower.includes("$(")) return true;
  if (/[<>]/.test(lower)) return true;
  if (lower.includes("\n")) return true;
  return false;
}

function isDangerousGit(command: string): boolean {
  const lower = command.trim().toLowerCase();
  if (!lower.startsWith("git ")) return false;
  const dangerous = [
    "git push --force", "git push -f",
    "git remote add", "git remote set-url",
    "git reset --hard", "git clean -f",
    "git reflog delete", "git update-ref -d",
    "git credential", "git gc",
  ];
  return dangerous.some((d) => lower.includes(d));
}

// Safe make targets: only check-only/build/test operations that are
// low risk. Operational targets like install, deploy, run, dev, clean
// are excluded because they can side-effect the system or modify state
// beyond the workspace.
const SAFE_MAKE_TARGETS = new Set([
  "build", "test", "check",
  "lint", "vet", "typecheck", "generate",
]);

export function isSafeMakeCommand(command: string): boolean {
  const lower = command.trim().toLowerCase();

  // Reject variable assignments (make VAR=value) and shell metacharacters
  // that can inject arbitrary commands: ; && || ` $( < > | \n \r
  const hasMetachar = /[;&|`$]/.test(lower) || /[<>]/.test(lower) || lower.includes("\n") || lower.includes("\r");
  if (hasMetachar) return false;

  // "make" with no args runs the default target (typically build/test).
  if (/^make$/.test(lower)) return true;

  // Split into tokens after "make" and check EVERY token.
  // No flags (-f, --file, -C, etc.), no variable assignments, and
  // every target must be a known safe target or safe-X compound.
  const rest = lower.slice(5).trim();
  if (!rest) return true; // just "make "
  const tokens = rest.split(/\s+/);

  for (const tok of tokens) {
    // Reject flag-style tokens (-f, --file, -C, --directory, etc.)
    if (tok.startsWith("-")) return false;
    // Reject variable assignments (VAR=value)
    if (tok.includes("=")) return false;
    // Check if token is a safe target or compound variant.
    let ok = false;
    for (const safe of SAFE_MAKE_TARGETS) {
      if (tok === safe) { ok = true; break; }
      if (tok.startsWith(safe + "-") || tok.startsWith(safe + "_")) { ok = true; break; }
    }
    if (!ok) return false;
  }
  return true;
}

export function matchesBuildOrTest(command: string): boolean {
  const lower = command.trim().toLowerCase();
  const buildPatterns = [
    /^go\s+(build|install|mod)/,
    /^npm\s+run\s+(build|prod|compile|typecheck|check)/,
    /^npx\s+(tsc|esbuild|webpack)/,
    /^cargo\s+(build|check)/,
    /^dotnet\s+(build|publish)/,
    /^(gradle\s+build|mvn\s+(compile|package))/,
    /^bun\s+run\s+build/,
    /^yarn(\s+run)?\s+build/,
    /^tsc(\s|$)/,
  ];
  const testPatterns = [
    /^go\s+(test|vet|fmt)/,
    /^npm\s+(test|run\s+test)/,
    /^npx\s+(jest|mocha|vitest)/,
    /^yarn\s+(test|run\s+test)/,
    /^bun\s+test/,
    /^cargo\s+test/,
    /^dotnet\s+test/,
    /^gradle\s+test/,
    /^mvn\s+test/,
    /^pytest/,
    /^rspec/,
    /^rails\s+test/,
  ];
  // Restrict make to safe targets only.
  if (/^make(\s|$)/.test(lower)) {
    if (!isSafeMakeCommand(command)) return false;
    return true; // safe make (including bare `make`) is allowed
  }
  return [...buildPatterns, ...testPatterns].some((p) => p.test(lower));
}

// gitHasSensitiveArgs checks whether a git command references sensitive
// file paths in its arguments (e.g. .env, .ssh/*, .pi/*, .aurelia/config/*,
// .git/config) or uses --no-index which can read arbitrary files.
// Must be called BEFORE matchesSafeGit so that even "git diff" or "git show"
// commands are denied when their arguments reference sensitive data.
export function gitHasSensitiveArgs(command: string): boolean {
  const lower = command.trim().toLowerCase();
  if (!lower.startsWith("git ")) return false;

  // git diff --no-index compares arbitrary files outside the repo.
  if (lower.includes("--no-index")) return true;

  // Check ref-based paths: HEAD:.env, HEAD:.git/config, etc.
  // These show file contents from git history which may contain secrets.
  if (/HEAD\s*:\s*\.(env|ssh|git\/config)\b/i.test(command)) return true;

  // Check explicit file arguments for sensitive path patterns.
  // Note: (?:^|\s) prefix so ".env" is matched after space separator, not
  // \b (word boundary) — because '.' is non-word, \b fails between space and ..
  const args = command.slice(3).trim(); // everything after "git"
  if (/(?:^|\s)\.env(?:\b|$)/.test(args)) return true;
  if (/\.ssh(?:\/|$)/.test(args)) return true;
  if (/\.pi(?:\/|$)/.test(args)) return true;
  if (/\.aurelia\/config(?:\/|$)/.test(args)) return true;
  if (/\.notebooklm(?:\/|$)/.test(args)) return true;
  if (/\.git\/config(?:\b|$)/.test(args)) return true;
  if (/~\/\./.test(args)) return true; // ~/. pattern indicates home-dir access

  return false;
}

export function matchesSafeGit(command: string): boolean {
  const lower = command.trim().toLowerCase();
  const safePrefixes = [
    "git status", "git diff", "git log", "git show",
    "git branch", "git checkout", "git stash list",
    "git describe", "git rev-parse", "git rev-list",
    // Intentionally excludes "git config": reveals remote tokens, credential
    // helpers, emails, and .git/config contents. Use /cwd or Read instead.
    "git ls-files", "git ls-tree",
    "git tag", "git blame", "git shortlog",
    "git cherry", "git cherry-pick --abort",
  ];
  return safePrefixes.some((p) => lower.startsWith(p));
}

function isPathInsideCwd(path: string, cwd: string, allowedOutside: string[]): boolean {
  if (!path || !cwd) return true;
  const clean = path.replace(/\\/g, "/");
  const cwdNorm = cwd.replace(/\\/g, "/").replace(/\/+$/, "");

  // Relative path starting with .. is outside.
  if (clean === ".." || clean.startsWith("../")) return false;

  // "." is the CWD itself — always allowed.
  if (clean === ".") return true;

  if (!clean.startsWith("/")) {
    // Relative path (not starting with ..): resolve against cwd, then apply
    // boundary comparison. This catches nested traversal like
    // "subdir/../../outside" that resolves outside cwd.
    const resolved = resolve(cwdNorm, clean);
    const cwdResolved = resolve(cwdNorm);
    if (resolved.startsWith(cwdResolved + "/") || resolved === cwdResolved) {
      return true;
    }
    // Check allowlist.
    for (const allowed of allowedOutside) {
      const allowedResolved = resolve(allowed.replace(/\\/g, "/"));
      if (resolved.startsWith(allowedResolved + "/") || resolved === allowedResolved) {
        return true;
      }
    }
    return false;
  }

  // Normalize with path.resolve to collapse "..", ".", and redundant segments
  // before boundary comparison. This prevents traversal via
  // /repo/subdir/../../secret from bypassing the check.
  const resolved = resolve(clean);
  const cwdResolved = resolve(cwdNorm);

  // Reject if resolved path falls outside cwd.
  if (!resolved.startsWith(cwdResolved + "/") && resolved !== cwdResolved) {
    // Not under cwd — check allowlist.
    for (const allowed of allowedOutside) {
      // Normalize allowed paths too to avoid /tmp/foo vs /tmp/foobar prefix bypass.
      const allowedResolved = resolve(allowed.replace(/\\/g, "/"));
      if (resolved.startsWith(allowedResolved + "/") || resolved === allowedResolved) {
        return true;
      }
    }
    return false;
  }

  return true;
}

// ── WebFetch URL policy (SSRF prevention) ────────────────────────────────────
//
// Checks a URL for known private/internal IP ranges to prevent Server-Side
// Request Forgery (SSRF) via the WebFetch tool. Uses native URL parsing and
// string/number checks — no external dependencies.
//
// Residual risk: DNS rebinding (a domain resolving to an internal IP after the
// URL-string check) and redirect-based SSRF (a public server redirecting to an
// internal IP after the initial check) are not mitigated here — those require
// runtime DNS resolution and redirect-following policy at the network layer.
function isBlockedWebFetchURL(
  urlString: string,
): { blocked: true; reason: string } | { blocked: false } {
  let url: URL;
  try {
    url = new URL(urlString);
  } catch {
    return { blocked: true, reason: "URL is invalid or unparseable" };
  }

  const hostname = url.hostname;
  if (!hostname) {
    return { blocked: true, reason: "URL has no hostname" };
  }

  // Well-known loopback hostnames.
  const lower = hostname.toLowerCase();
  if (
    lower === "localhost" ||
    lower === "localhost.localdomain" ||
    lower === "localhost6" ||
    lower === "localhost6.localdomain6"
  ) {
    return { blocked: true, reason: "URL targets loopback address" };
  }

  // Shared check for IPv4 octets: returns a blocked result if the address
  // is private/reserved, or null to let the caller continue.
  const checkIPv4 = (
    octets: number[],
  ): { blocked: true; reason: string } | null => {
    // 0.0.0.0/8 — "this network" (RFC 1122), non-routable.
    if (octets[0] === 0) {
      return { blocked: true, reason: "URL targets unspecified address" };
    }
    // 127.0.0.0/8 — loopback.
    if (octets[0] === 127) {
      return { blocked: true, reason: "URL targets loopback address" };
    }
    // 169.254.0.0/16 — link-local (includes cloud metadata 169.254.169.254).
    if (octets[0] === 169 && octets[1] === 254) {
      return { blocked: true, reason: "URL targets link-local address" };
    }
    // 10.0.0.0/8 — private.
    if (octets[0] === 10) {
      return { blocked: true, reason: "URL targets private IP address" };
    }
    // 172.16.0.0/12 — private.
    if (octets[0] === 172 && octets[1] >= 16 && octets[1] <= 31) {
      return { blocked: true, reason: "URL targets private IP address" };
    }
    // 192.168.0.0/16 — private.
    if (octets[0] === 192 && octets[1] === 168) {
      return { blocked: true, reason: "URL targets private IP address" };
    }
    return null;
  };

  // IPv4 literal check.
  const ipv4Match = hostname.match(/^(\d+)\.(\d+)\.(\d+)\.(\d+)$/);
  if (ipv4Match) {
    const octets = ipv4Match.slice(1).map(Number);
    if (octets.some((o) => o > 255)) {
      return { blocked: true, reason: "URL has invalid IP address" };
    }
    const blocked = checkIPv4(octets);
    if (blocked) return blocked;
    // Public IPv4 — allow.
    return { blocked: false };
  }

  // IPv6 literal check.
  // Also catches IPv4-mapped IPv6 (e.g. [::ffff:127.0.0.1]).
  if (hostname.includes(":")) {
    const ipv6 = hostname.toLowerCase().replace(/^\[|\]$/g, "");

    // ::1 — loopback.
    if (ipv6 === "::1" || ipv6 === "0:0:0:0:0:0:0:1") {
      return { blocked: true, reason: "URL targets loopback address" };
    }

    // fc00::/7 — unique local address (ULA).
    if (ipv6.startsWith("fc") || ipv6.startsWith("fd")) {
      return { blocked: true, reason: "URL targets unique local address (ULA)" };
    }

    // IPv4-mapped IPv6 (e.g. [::ffff:127.0.0.1]).
    // Node's URL class serializes the embedded IPv4 as hex groups
    // (::ffff:7f00:1) rather than dotted-decimal (::ffff:127.0.0.1),
    // so we try both forms.
    let embeddedOctets: number[] | null = null;
    const ipv4MappedHex = ipv6.match(/^::ffff:([0-9a-f]{1,4}):([0-9a-f]{1,4})$/);
    if (ipv4MappedHex) {
      const hi = parseInt(ipv4MappedHex[1], 16);
      const lo = parseInt(ipv4MappedHex[2], 16);
      embeddedOctets = [
        (hi >> 8) & 0xff,
        hi & 0xff,
        (lo >> 8) & 0xff,
        lo & 0xff,
      ];
    } else {
      const ipv4MappedMixed = ipv6.match(
        /^::ffff:(\d+)\.(\d+)\.(\d+)\.(\d+)$/,
      );
      if (ipv4MappedMixed) {
        embeddedOctets = ipv4MappedMixed.slice(1).map(Number);
      }
    }
    if (embeddedOctets) {
      const blocked = checkIPv4(embeddedOctets);
      if (blocked) return blocked;
      // Embedded public IPv4 — allow via IPv6.
      return { blocked: false };
    }

    // Any other IPv6 — allow (public range).
    return { blocked: false };
  }

  // DNS hostname (not localhost, not an IP literal) — allow.
  return { blocked: false };
}

export function evaluateToolPolicy(
  toolName: string,
  input: Record<string, unknown>,
  security: SecurityContext,
): PolicyDecision {
  const cfg = security;
  const mode = cfg.mode || "block";
  // Cron MCP gating runs before the privileged bypass: an approved MCP server
  // allowlist is a per-job grant, not a profile privilege.
  if (
    cfg.request_source === "cron" &&
    (toolName === "mcp" || toolName === "mcpScript" || toolName.startsWith("mcp__"))
  ) {
    return evaluateCronMCPPolicy(toolName, input, cfg);
  }
  if (cfg.profile === "privileged") {
    return { decision: "allow", reason: "privileged profile bypass" };
  }

  switch (toolName) {
    case "Read":
    case "Grep":
    case "Glob":
    case "LS": {
      const path = (input.path as string) || "";
      if (!path) return { decision: "allow" };

      // Check sensitive paths.
      const patterns = cfg.sensitive_paths || DEFAULT_SENSITIVE_PATTERNS;
      if (isSensitivePath(path, patterns)) {
        const reason = `access to sensitive path blocked: ${path}`;
        if (mode === "warn") return { decision: "allow", reason: "[WARN] " + reason };
        return { decision: "block", reason };
      }

      // Check cwd boundary for file/directory read-like tools. Grep/Glob/LS can
      // expose content or project structure, so they must not escape the bound cwd.
      if (cfg.cwd && !isPathInsideCwd(path, cfg.cwd, cfg.allowed_outside_cwd || [])) {
        const reason = `path outside working directory: ${path}`;
        if (mode === "warn") return { decision: "allow", reason: "[WARN] " + reason };
        return { decision: "block", reason };
      }
      return { decision: "allow" };
    }

    case "Write":
    case "Edit": {
      const path = (input.path as string) || "";
      if (!path) return { decision: "allow" };

      // Check sensitive paths.
      const patterns = cfg.sensitive_paths || DEFAULT_SENSITIVE_PATTERNS;
      if (isSensitivePath(path, patterns)) {
        return { decision: "block", reason: `write to sensitive path blocked: ${path}` };
      }

      // Check cwd boundary.
      if (cfg.cwd && !isPathInsideCwd(path, cfg.cwd, cfg.allowed_outside_cwd || [])) {
        const reason = `write to path outside working directory: ${path}`;
        if (mode === "warn") return { decision: "allow", reason: "[WARN] " + reason };
        return { decision: "block", reason };
      }
      return { decision: "allow" };
    }

    case "Bash": {
      const command = (input.command as string) || "";
      if (!command) return { decision: "allow" };

      // Security-critical checks run FIRST, before any broad allowlist,
      // so destructive/exfil patterns cannot hide behind build/test matches.
      //
      // 1. Destructive commands (rm -rf /, sudo, mkfs, etc.)
      if (isDestructiveCommand(command)) {
        const reason = `destructive command blocked: ${redactedCommandExcerpt(command, 80)}`;
        if (mode === "warn") return { decision: "allow", reason: "[WARN] " + reason };
        return { decision: "block", reason };
      }

      // 2. Exfiltration (network tools reading sensitive files)
      if (isExfiltrationCommand(command)) {
        const reason = `exfiltration blocked: ${redactedCommandExcerpt(command, 80)}`;
        if (mode === "warn") return { decision: "allow", reason: "[WARN] " + reason };
        return { decision: "block", reason };
      }

      // 3. Environment access (env, printenv, secret patterns)
      if (matchesEnvAccess(command)) {
        const reason = "environment access blocked: command reads env vars or secrets";
        if (mode === "warn") return { decision: "allow", reason: "[WARN] " + reason };
        return { decision: "block", reason };
      }

      // 4. Dangerous git operations
      if (isDangerousGit(command)) {
        const reason = "dangerous git operation blocked";
        if (mode === "warn") return { decision: "allow", reason: "[WARN] " + reason };
        return { decision: "block", reason };
      }

      // 5. Unsafe make commands — blocked explicitly so they don't fall
      // through to the default allow below. Safe make commands (check-only
      // build/test targets, no metacharacters) pass through to build/test.
      if (/^make(\s|$)/.test(command) && !isSafeMakeCommand(command)) {
        const reason = `unsafe make blocked: ${redactedCommandExcerpt(command, 80)}`;
        if (mode === "warn") return { decision: "allow", reason: "[WARN] " + reason };
        return { decision: "block", reason };
      }

      // 6. Shell composition check — deny multi-command composition (&&, ||,
      //    ;, |, backticks, $(, >, <, \n) BEFORE safe git/build/test matching.
      //    This prevents bypasses like "git status && whoami" or "go test ./...; curl".
      if (hasShellComposition(command)) {
        const reason = `shell composition blocked: ${redactedCommandExcerpt(command, 120)}`;
        if (mode === "warn") return { decision: "allow", reason: "[WARN] " + reason };
        return { decision: "block", reason };
      }

      // 7. Git sensitive args check — deny even safe git subcommands when
      //    their arguments reference sensitive paths (.env, .ssh, .pi,
      //    .aurelia/config, .git/config) or use --no-index. This prevents
      //    "git show HEAD:.env" and "git diff --no-index ~/.ssh/id_rsa /tmp/x".
      if (/^git\s/.test(command.trim()) && gitHasSensitiveArgs(command)) {
        const reason = `git sensitive args blocked: ${redactedCommandExcerpt(command, 120)}`;
        if (mode === "warn") return { decision: "allow", reason: "[WARN] " + reason };
        return { decision: "block", reason };
      }

      // 8. Safe git commands allowed.
      if (matchesSafeGit(command)) {
        return { decision: "allow", reason: "safe git command allowed" };
      }

      // 8. Build and test commands — safe subset only.
      if (matchesBuildOrTest(command)) {
        return { decision: "allow", reason: "build/test command allowed" };
      }

      // 9. Fail-closed: execute_safe profile denies all non-allowlisted Bash.
      //    Shell composition (step 6) has already been checked, so any
      //    command reaching here is a single command with no shell chaining.
      if (cfg.profile === "execute_safe") {
        const reason = `command not on allowlist: ${redactedCommandExcerpt(command, 120)}`;
        if (mode === "warn") return { decision: "allow", reason: "[WARN] " + reason };
        return { decision: "block", reason };
      }

      return { decision: "allow" };
    }

    case "WebFetch": {
      const url = (input.url as string) || "";
      if (!url) {
        const reason = "WebFetch blocked: no URL provided";
        if (mode === "warn") return { decision: "allow", reason: "[WARN] " + reason };
        return { decision: "block", reason };
      }

      const check = isBlockedWebFetchURL(url);
      if (check.blocked) {
        const reason = `WebFetch blocked: ${check.reason}`;
        if (mode === "warn") return { decision: "allow", reason: "[WARN] " + reason };
        return { decision: "block", reason };
      }

      return { decision: "allow" };
    }

    default:
      return { decision: "allow" };
  }
}

// evaluateCronMCPPolicy enforces the per-job MCP grant. The gateway exposes a
// single mcp tool that can reach every configured server, so the allowlist must
// be checked on the call input, not only in the tool registry.
function evaluateCronMCPPolicy(
  toolName: string,
  input: Record<string, unknown>,
  cfg: SecurityContext,
): PolicyDecision {
  if (toolName !== "mcp") {
    return {
      decision: "block",
      reason:
        "direct or script MCP tools are not available to cron; use the mcp gateway with an approved server",
    };
  }
  const allowed = cfg.allowed_mcp_servers ?? [];
  if (input.action !== undefined) {
    return {
      decision: "block",
      reason: "mutating MCP gateway actions are blocked for cron",
    };
  }
  if (input.cancelTask !== undefined) {
    return {
      decision: "block",
      reason: "MCP task cancellation is blocked for cron",
    };
  }
  const server = typeof input.server === "string" ? input.server : "";
  const connect = typeof input.connect === "string" ? input.connect : "";
  const instructions =
    typeof input.instructions === "string" ? input.instructions : "";
  // Server names are case-sensitive and not trimmed: the adapter resolves them
  // exactly. Validate every server-bearing field, not just the first one, so a
  // call cannot smuggle a second server alongside an approved one.
  const serverFields = [server, connect, instructions].filter((value) => value !== "");
  for (const candidate of serverFields) {
    if (!allowed.includes(candidate)) {
      return { decision: "block", reason: `MCP server not approved: ${candidate}` };
    }
  }

  if (input.tool !== undefined) {
    if (!server) {
      return {
        decision: "block",
        reason: "MCP tool calls from cron must name the approved server with server",
      };
    }
    return { decision: "allow" };
  }
  if (serverFields.length > 0) {
    return { decision: "allow" };
  }
  return {
    decision: "block",
    reason: "MCP calls from cron must name an approved server",
  };
}

const auditLogMaxBytes = 5 * 1024 * 1024;
const auditLogBackups = 3;
const MAX_AUDIT_LINE_BYTES = 16 * 1024;

function auditLogPath(): string {
  const root = process.env.AURELIA_HOME?.trim() || join(homedir(), ".aurelia");
  return join(root, "audit.log");
}

function rotateAuditLogIfNeeded(path: string, incomingBytes: number): void {
  try {
    if (!existsSync(path)) return;
    const size = statSync(path).size;
    if (size + incomingBytes <= auditLogMaxBytes) return;
    if (auditLogBackups <= 0) {
      truncateSync(path, 0);
      return;
    }
    for (let i = auditLogBackups - 1; i >= 1; i--) {
      const oldPath = `${path}.${i}`;
      const newPath = `${path}.${i + 1}`;
      if (existsSync(oldPath)) renameSync(oldPath, newPath);
    }
    renameSync(path, `${path}.1`);
  } catch {
    // Audit logging must never block tool execution.
  }
}

function writeAuditFile(line: string): void {
  try {
    if (serializedByteLength(line) > MAX_AUDIT_LINE_BYTES) return;
    const path = auditLogPath();
    mkdirSync(dirname(path), { recursive: true, mode: 0o700 });
    rotateAuditLogIfNeeded(path, Buffer.byteLength(line));
    appendFileSync(path, line, { encoding: "utf8", mode: 0o600 });
  } catch {
    // Audit logging must never block tool execution.
  }
}

function logAudit(entry: AuditEntry): void {
  entry.timestamp = new Date().toISOString();
  entry.redacted = true;
  // Redact BEFORE serialization so secrets in reason/cwd/agent_name
  // are caught (see redaction-before-truncation.md).
  // Token redaction first, then path redaction, so both are caught.
  const sanitizeAuditText = (value: unknown, maxRunes: number): string => {
    // Path and credential redaction happen before control removal/truncation.
    const redacted = redactAuditPath(redactSDKError(typeof value === "string" ? value : String(value ?? "")));
    return truncateBridgeRunes(removeBridgeControls(redacted), maxRunes);
  };
  entry.decision = sanitizeAuditText(entry.decision, 64);
  entry.tool_name = sanitizeAuditText(entry.tool_name, 128);
  entry.reason = sanitizeAuditText(entry.reason, MAX_BRIDGE_LOG_RUNES);
  entry.cwd = sanitizeAuditText(entry.cwd, MAX_EVENT_VALUE_RUNES);
  entry.profile = sanitizeAuditText(entry.profile, 64);
  if (entry.agent_name) entry.agent_name = sanitizeAuditText(entry.agent_name, 128);
  let serialized = JSON.stringify(entry);
  if (serializedByteLength(serialized) > MAX_AUDIT_LINE_BYTES) {
    // Never slice serialized JSON: that can create invalid durable output and
    // can cut a redaction marker/secret at the boundary. Use a static bounded
    // fallback instead.
    serialized = JSON.stringify({
      timestamp: entry.timestamp,
      decision: entry.decision,
      tool_name: entry.tool_name,
      profile: entry.profile,
      redacted: true,
      audit_truncated: true,
    });
  }
  const line = "[security] " + serialized + "\n";
  process.stderr.write(line);
  writeAuditFile(line);
}

type BeforeToolCall = NonNullable<
  Awaited<ReturnType<typeof createAgentSession>>["session"]["agent"]["beforeToolCall"]
>;

// Install the policy wrapper after AgentSession has installed extension hooks.
// The returned teardown restores that original hook exactly, so extensions keep
// their own interception lifecycle when Aurelia releases a chat session.
export function installSecurityHook(
  agent: { beforeToolCall?: BeforeToolCall },
  security: SecurityContext,
  audit: (entry: AuditEntry) => void = logAudit,
): () => void {
  const origBeforeToolCall = agent.beforeToolCall;
  if (typeof origBeforeToolCall !== "function") {
    throw new Error("security hook not available: PI SDK version too old");
  }

  const { chat_id, agent_name, profile, cwd } = security;
  agent.beforeToolCall = async (ctx, signal) => {
    const decision = evaluateToolPolicy(
      ctx.toolCall.name,
      ctx.args as Record<string, unknown>,
      security,
    );

    audit({
      decision: decision.decision,
      tool_name: ctx.toolCall.name,
      reason: decision.reason || "",
      chat_id,
      agent_name,
      profile,
      cwd,
      redacted: true,
    });

    if (decision.decision === "block") {
      redactedLog(`security block: tool=${ctx.toolCall.name} reason=${decision.reason}`);
      return { block: true, reason: decision.reason };
    }
    if (decision.decision === "rewrite" && decision.input) {
      if (typeof ctx.args === "object" && ctx.args !== null) {
        Object.assign(ctx.args, decision.input);
      }
    }

    // Extensions are invoked only after Aurelia's policy has allowed or
    // rewritten the shared args object. A throwing extension is logged but
    // cannot convert an allowed policy decision into an unexpected block.
    try {
      return await origBeforeToolCall(ctx, signal);
    } catch (hookError) {
      redactedLog(
        `security: tool=${ctx.toolCall.name} extension hook threw, allowing: ${
          hookError instanceof Error ? hookError.message : String(hookError)
        }`,
      );
      return undefined;
    }
  };

  return () => {
    agent.beforeToolCall = origBeforeToolCall;
  };
}

function textFromContent(content: unknown): string {
  if (!Array.isArray(content)) return "";
  let text = "";
  let usedRunes = 0;
  for (const item of content.slice(0, MAX_TOOL_INPUT_ITEMS)) {
    if (typeof item !== "object" || item === null) continue;
    const block = item as Record<string, unknown>;
    if (block.type !== "text" || typeof block.text !== "string") continue;
    const safeBlock = sanitizeBridgeText(block.text, MAX_EVENT_TEXT_RUNES);
    const piece = truncateBridgeRunes(safeBlock, MAX_EVENT_TEXT_RUNES - usedRunes);
    text += piece;
    usedRunes += Array.from(piece).length;
    if (usedRunes >= MAX_EVENT_TEXT_RUNES) break;
  }
  return text;
}

function textFromMessageContent(content: unknown): string {
  if (typeof content === "string") return content;
  if (Array.isArray(content)) return textFromContent(content);
  if (typeof content !== "object" || content === null) return "";

  const obj = content as Record<string, unknown>;
  if (typeof obj.text === "string") return obj.text;
  if (obj.content !== undefined) return textFromMessageContent(obj.content);
  return "";
}

function sessionMessageTimestampISO(msg: Record<string, unknown>): string | undefined {
  const raw = msg.timestamp;
  if (typeof raw === "number" && Number.isFinite(raw)) {
    return new Date(raw).toISOString();
  }
  if (typeof raw === "string" && raw.trim() !== "") {
    const parsed = Date.parse(raw);
    if (Number.isFinite(parsed)) return new Date(parsed).toISOString();
  }
  return undefined;
}

function sessionHistoryFromMessages(messages: unknown[], limit = 100): SessionHistoryMessage[] {
  const history: SessionHistoryMessage[] = [];
  for (const raw of messages) {
    if (typeof raw !== "object" || raw === null) continue;

    const msg = raw as Record<string, unknown>;
    const role = typeof msg.role === "string" ? msg.role : "";
    const sender = role === "user" ? "Igor" : role === "assistant" ? "Aurelia" : "";
    if (!sender) continue;

    const text = textFromMessageContent(msg.content).trim();
    if (!text) continue;

    // PI stores message timestamps as Unix milliseconds; normalize to ISO for Go.
    const timestamp = sessionMessageTimestampISO(msg);
    history.push({ sender, text, ...(timestamp ? { timestamp } : {}) });
  }
  if (history.length <= limit) return history;
  return history.slice(history.length - limit);
}

// Bound the serialized get-session-history payload so it always stays below
// the Go side's result-content cap (MAX_RESULT_CONTENT_RUNES /
// maxEventResultContentBytes = 256K) and the NDJSON line ceiling (10MB) —
// sanitizeOutEvent truncates `content` by runes and a history JSON cut
// mid-string would fail the Go side's json.Unmarshal with "unexpected end of
// JSON input" (observed with long sessions whose history JSON exceeded the
// cap). Each message text is truncated to maxTextRunes and the list is
// trimmed newest-first until the serialized payload fits maxPayloadRunes,
// keeping the emitted JSON always valid.
//
// The per-message limit must be large enough for a real answer: at 400 runes
// every long reply was cut mid-sentence in the transcript (the TUI and the
// desktop client both render this history). 8K runes covers a full response
// while the 192K payload budget still leaves headroom below the 256K cap.
export function boundSessionHistoryPayload(
  history: SessionHistoryMessage[],
  maxTextRunes = 6_000,
  maxPayloadRunes = 192_000,
): SessionHistoryMessage[] {
  const bounded: SessionHistoryMessage[] = [];
  let budget = maxPayloadRunes;
  for (let i = history.length - 1; i >= 0; i--) {
    const msg = history[i];
    const text = truncateBridgeRunes(msg.text, maxTextRunes);
    const entry: SessionHistoryMessage = {
      sender: msg.sender,
      text,
      ...(msg.timestamp ? { timestamp: msg.timestamp } : {}),
    };
    const cost = Array.from(JSON.stringify(entry)).length;
    if (budget - cost < 0) break;
    budget -= cost;
    bounded.push(entry);
  }
  bounded.reverse();
  return bounded;
}

export function resolveModel(
  modelRuntime: Pick<ModelRuntime, "getModel" | "getModels">,
  provider: string | undefined,
  modelID: string | undefined,
) {
  if (!modelID) return undefined;

  const mappedProvider = mapProvider(provider);
  const mappedModel = mapModelForProvider(mappedProvider, modelID);

  // Native PI SDK resolution
  if (mappedProvider) {
    const found = modelRuntime.getModel(mappedProvider, mappedModel);
    if (found) return found;
  }

  // Fallback: exact ID match among all models
  return modelRuntime.getModels().find((m) => m.id === mappedModel);
}

async function createModelRuntime(agentDir: string): Promise<ModelRuntime> {
  return ModelRuntime.create({
    authPath: join(agentDir, "auth.json"),
    modelsPath: join(agentDir, "models.json"),
    modelsStorePath: join(agentDir, "models-store.json"),
    allowModelNetwork: false,
  });
}

export const SESSION_RESUME_MISSING = "session_resume_missing";

/** SessionResumeMissingError marks an explicit opts.resume that cannot be
 * opened (deleted, corrupt, or unknown ID). The bridge must fail the request
 * with this typed code instead of silently creating and adopting a new
 * session. */
export class SessionResumeMissingError extends Error {
  readonly code = SESSION_RESUME_MISSING;
  constructor(target: string, reason: string) {
    super(`session resume target is unavailable (${reason}): ${redactSDKError(target)}`);
    this.name = "SessionResumeMissingError";
  }
}

/** The subset of RequestOptions that drives session resolution. Kept
 * structural so tests can drive resolution without a full request. */
export interface SessionResolutionOptions {
  resume?: string;
  continue?: boolean;
  cwd?: string;
  persist_session?: boolean;
}

/** Injectable SessionManager surface so resolution order and the
 * explicit-resume-missing contract are testable hermetically. */
export interface SessionManagerDeps {
  existsSync: (path: string) => boolean;
  /** Structural subset of PI's SessionInfo: the resolution only needs
   * id and path. */
  listAll: () => Promise<Array<{ id: string; path: string }>>;
  open: (file: string, cwd: string) => SessionManager;
  create: (cwd: string) => SessionManager;
  inMemory: (cwd: string) => SessionManager;
  sessionByID: ReadonlyMap<string, SessionLookup>;
  log?: (message: string) => void;
}

export function productionSessionManagerDeps(): SessionManagerDeps {
  return {
    existsSync: (path: string) => existsSync(path),
    listAll: () => SessionManager.listAll(),
    open: (file: string, cwd: string) => SessionManager.open(file, undefined, cwd),
    create: (cwd: string) => SessionManager.create(cwd),
    inMemory: (cwd: string) => SessionManager.inMemory(cwd),
    sessionByID,
    log: redactedLog,
  };
}

// openResumeTarget opens a resolved session file. For an explicit resume an
// open failure (e.g. corrupt file) becomes SessionResumeMissingError; an
// implicit continuation target keeps the raw SDK error and never falls back
// to a created session (unchanged legacy behavior).
async function openResumeTarget(deps: SessionManagerDeps, file: string, cwd: string, explicit: boolean): Promise<SessionManager> {
  try {
    return deps.open(file, cwd);
  } catch (err: unknown) {
    if (!explicit) throw err;
    const reason = err instanceof Error ? err.message : String(err);
    throw new SessionResumeMissingError(file, reason);
  }
}

/** resolveSessionManagerWith resolves the session manager for one request.
 * Resolution order for a target: cached session file → direct path →
 * session-ID match via listAll. When the target came from an explicit
 * opts.resume and none resolves or opens, it fails with
 * SessionResumeMissingError and never creates a session. Implicit
 * continuation (Continue/lastSessionID) keeps the legacy create fallback,
 * and requests without a target still create a session normally. */
export async function resolveSessionManagerWith(
  deps: SessionManagerDeps,
  opts: SessionResolutionOptions | undefined,
  implicitTarget: string,
): Promise<SessionManager> {
  const cwd = opts?.cwd || process.cwd();
  if (opts?.persist_session === false) {
    return deps.inMemory(cwd);
  }

  const explicitResume = opts?.resume || "";
  const target = explicitResume || (opts?.continue ? implicitTarget : "");
  if (target) {
    const cached = deps.sessionByID.get(target);
    if (cached?.file && deps.existsSync(cached.file)) {
      return openResumeTarget(deps, cached.file, cwd, Boolean(explicitResume));
    }

    if (deps.existsSync(target)) {
      return openResumeTarget(deps, target, cwd, Boolean(explicitResume));
    }

    const sessions = await deps.listAll();
    const match = sessions.find((session) => session.id === target || session.id.startsWith(target));
    if (match) {
      return openResumeTarget(deps, match.path, cwd, Boolean(explicitResume));
    }

    if (explicitResume) {
      throw new SessionResumeMissingError(explicitResume, "not found as a cached file, path, or session id");
    }
    deps.log?.(`session not found for resume=${redactSDKError(target)}; starting a new session`);
  }

  return deps.create(cwd);
}

async function resolveSessionManager(opts: RequestOptions | undefined): Promise<SessionManager> {
  return resolveSessionManagerWith(productionSessionManagerDeps(), opts, lastSessionID);
}

// ── Create PI Session ───────────────────────────────────────────────────────

// Serialize createPiSession calls to prevent concurrent extension loading
// (resourceLoader.reload, SQLite open, etc.) from crashing the bridge when
// lifecycle get-session-stats runs while a query is in progress.
export function createPiSessionSerializer(): <T>(create: () => Promise<T>, isCanceled?: () => boolean) => Promise<T> {
  let piSessionLock: Promise<void> = Promise.resolve();
  async function serialize<T>(create: () => Promise<T>, isCanceled?: () => boolean): Promise<T> {
    const prev = piSessionLock;
    let release: () => void;
    piSessionLock = new Promise<void>((resolve) => { release = resolve; });
    try {
      await prev;
      if (isCanceled?.()) throw new Error("request canceled");
      return await create();
    } finally { release!(); }
  }
  return serialize;
}
async function createPiSessionSerialized(opts: RequestOptions | undefined) {
  const created = await createPiSessionInner(opts);
  markBridgeSessionExtensionRuntimeLoaded(created.session);
  return created;
}
const serializePiSessionCreation = createPiSessionSerializer();

const createPiSession = (opts: RequestOptions | undefined, isCanceled?: () => boolean) =>
  serializePiSessionCreation(createPiSessionSerialized.bind(undefined, opts), isCanceled);

async function createPiSessionInner(opts: RequestOptions | undefined) {
  const cwd = opts?.cwd || process.cwd();
  const agentDir = piAgentDir() || getAgentDir();
  const settingsManager = opts?.no_user_settings
    ? SettingsManager.inMemory({
        compaction: { enabled: true },
        retry: { enabled: true, maxRetries: 2 },
      })
    : SettingsManager.create(cwd, agentDir);

  const modelRuntime = await createModelRuntime(agentDir);
  const model = resolveModel(modelRuntime, opts?.provider, opts?.model);
  if (opts?.model && !model) {
    throw new Error(`Modelo não encontrado no PI registry: provider=${opts.provider ?? ""} model=${opts.model}. Use /model para listar os disponíveis.`);
  }

  const resourceLoader = new DefaultResourceLoader({
    cwd,
    agentDir,
    settingsManager,
    noContextFiles: false,  // let PI discover CLAUDE.md/AGENTS.md
    noExtensions: opts?.no_user_settings ?? false,
    noSkills: opts?.no_user_settings ?? false,
    noPromptTemplates: opts?.no_user_settings ?? false,
    noThemes: true,
    systemPromptOverride: () => opts?.system_prompt || undefined,
  });
  await resourceLoader.reload();

  const sessionManager = await resolveSessionManager(opts);

  // Build the effective tool allowlist. The PI SDK's extension system
  // (pi-mcp-adapter, pi-web-access) registers utility tools like `mcp`
  // and `code_search`; translateAllowedTools merges them in whenever
  // the profile provides any allowlist. Returning `undefined` lets the
  // PI SDK fall back to its default discovery — built-ins plus all
  // extension-registered tools. See EXTENSION_UTILITY_TOOLS above for
  // the exact membership.
  const effectiveTools = translateAllowedTools(opts?.allowed_tools, opts?.disallowed_tools);

  return createAgentSession({
    cwd,
    agentDir,
    modelRuntime,
    model,
    resourceLoader,
    sessionManager,
    settingsManager,
    tools: effectiveTools,
  });
}

// The SDK's print and RPC modes explicitly bind extensions before their first
// turn. The bridge is headless, so print mode provides the same lifecycle
// event without inventing a UI context. In particular, pi-mcp-adapter starts
// its lazy server initialization from the session_start event.
export async function bindBridgeSessionExtensions(
  session: BridgeSession,
): Promise<void> {
  const lifecycle = bridgeSessionLifecycleFor(session);
  if (lifecycle.bindingCompleted) return;

  lifecycle.extensionActivationStarted = true;
  try {
    await session.bindExtensions({ mode: "print" });
    lifecycle.bindingCompleted = true;
  } catch (err: unknown) {
    // bindExtensions emits session_start before it finishes resource setup.
    // If a later initialization step fails, give already-started extensions
    // the matching shutdown event before preserving the original bind error.
    await disposeBridgeSession(session);
    throw err;
  }
}

interface InFlightBridgeSessionBind {
  session: BridgeSession;
  promise: Promise<void>;
}

/**
 * Coordinates one query's created session with cancellation.
 *
 * handleQuery cannot publish a ChatSessionState until extension binding has
 * completed, so key-based cleanup alone cannot find a session while binding
 * is gated. This controller keeps the exact session and bind promise owned by
 * the request; cancel() waits for creation and binding to settle, then tears
 * down that exact session. The controller is intentionally independent from
 * provider calls, timers, and the global chat-session map so the race is
 * deterministic to exercise.
 */
export interface BridgeSessionRequestLifecycle {
  createSession<T extends { session: BridgeSession }>(factory: () => Promise<T>): Promise<T>;
  trackSession(session: BridgeSession): void;
  markSessionCreationComplete(): void;
  isCanceled(): boolean;
  bindSession(session: BridgeSession): Promise<void>;
  cancel(): Promise<void>;
}

export function createBridgeSessionRequestLifecycle(): BridgeSessionRequestLifecycle {
  let trackedSession: BridgeSession | undefined;
  let sessionCreationComplete = false;
  let resolveSessionCreation!: () => void;
  const sessionCreated = new Promise<void>((resolve) => {
    resolveSessionCreation = resolve;
  });
  let canceled = false;
  let inFlightBind: InFlightBridgeSessionBind | undefined;
  let cancelPromise: Promise<void> | undefined;

  const trackSession = (session: BridgeSession): void => {
    if (trackedSession && trackedSession !== session) {
      throw new Error("bridge request cannot track more than one session");
    }
    trackedSession = session;
    markBridgeSessionExtensionRuntimeLoaded(session);
  };

  const markSessionCreationComplete = (): void => {
    if (sessionCreationComplete) return;
    sessionCreationComplete = true;
    resolveSessionCreation();
  };

  const createSession = async <T extends { session: BridgeSession }>(
    factory: () => Promise<T>,
  ): Promise<T> => {
    try {
      const created = await factory();
      trackSession(created.session);
      return created;
    } finally {
      // The SDK factory is not cancelable. Resolving this in a finally block
      // makes both success and rejection observable to cancel(), without
      // changing the factory's provider/error semantics.
      markSessionCreationComplete();
    }
  };

  const bindSession = async (session: BridgeSession): Promise<void> => {
    if (trackedSession !== session) {
      throw new Error("bridge request bind does not match its tracked session");
    }
    if (canceled) {
      await disposeBridgeSession(session);
      throw new Error("request canceled");
    }

    // Calling bindBridgeSessionExtensions() has no await before it returns;
    // install the exact-session record before any other request callback can
    // run. cancel() then serializes disposal after this promise settles.
    const bindPromise = bindBridgeSessionExtensions(session);
    const pending: InFlightBridgeSessionBind = { session, promise: bindPromise };
    inFlightBind = pending;
    try {
      await bindPromise;
    } finally {
      if (inFlightBind === pending) inFlightBind = undefined;
    }
  };

  const cancel = (): Promise<void> => {
    canceled = true;
    if (!cancelPromise) {
      cancelPromise = (async () => {
        // If cancellation wins while createPiSession is still loading
        // extensions, wait until the created session is observable before
        // deciding whether exact cleanup is needed.
        await sessionCreated;

        const pending = inFlightBind;
        if (pending) {
          try {
            await pending.promise;
          } catch {
            // bindBridgeSessionExtensions preserves and rethrows the bind
            // error to handleQuery; cancellation must still finish teardown.
          }
        }
        if (trackedSession) {
          await disposeBridgeSession(trackedSession);
        }
      })();
    }
    return cancelPromise;
  };

  return {
    createSession,
    trackSession,
    markSessionCreationComplete,
    isCanceled: () => canceled,
    bindSession,
    cancel,
  };
}

export interface QueryCancellationLifecycle {
  markAbortIntent(): void; isAbortIntent(): boolean; emitTerminalOnce(event: OutEvent): boolean; cancel(reason: string): Promise<void>;
  abort(runAbort: () => Promise<void>): Promise<void>; isCanceled(): boolean;
  classifyCompletion(e: { piError?: string; stopReason?: string; lastErrorMsg?: string; zeroTokens: boolean; turnCount: number; assistantMessages: number }): { intentionalAbort: boolean; errorMessage?: string };
}

const PI_ABORT_STREAM_SIGNATURE = "OpenAI Responses stream ended before a terminal response event";

function queryCompletionErrorMessage(e: Parameters<QueryCancellationLifecycle["classifyCompletion"]>[0], realError: string | undefined): string | undefined {
  const explicit = realError || e.piError || e.lastErrorMsg;
  if (explicit) return explicit;
  if (e.stopReason === "error") return `PI SDK error (stopReason=error, 0 tokens)`;
  return !e.zeroTokens ? undefined : e.turnCount > 0 || e.assistantMessages > 0 ? `PI SDK completed with 0 tokens — possible API error (check provider credits/auth)` : `PI SDK completed with no work done`;
}

function classifyQueryCompletion(abortIntent: boolean, e: Parameters<QueryCancellationLifecycle["classifyCompletion"]>[0]): { intentionalAbort: boolean; errorMessage?: string } {
  const realError = [e.piError, e.lastErrorMsg].find(function isRealError(msg) { return Boolean(msg) && msg !== PI_ABORT_STREAM_SIGNATURE; });
  if (abortIntent && e.stopReason === "aborted" && !realError) return { intentionalAbort: true };
  if (!e.piError && !e.lastErrorMsg && e.stopReason !== "error" && !e.zeroTokens) return { intentionalAbort: false };
  return { intentionalAbort: false, errorMessage: queryCompletionErrorMessage(e, realError) || `PI SDK returned error state` };
}

export function createQueryCancellationLifecycle(deps: { emitTerminal: (event: OutEvent) => void; cleanup: () => Promise<void>; release: () => void }): QueryCancellationLifecycle {
  let abortIntent = false, canceled = false, terminalClaimed = false; let cleanupPromise: Promise<void> | undefined, cancelPromise: Promise<void> | undefined;
  const cleanupOnce = (): Promise<void> => {
    if (cleanupPromise) return cleanupPromise;
    deps.release();
    try { cleanupPromise = deps.cleanup(); } catch (err: unknown) { cleanupPromise = Promise.reject(err); }
    return cleanupPromise;
  };
  const emitTerminalOnce = (event: OutEvent): boolean => {
    if (terminalClaimed) return false;
    terminalClaimed = true; deps.emitTerminal(event); return true;
  };
  const cancel = (reason: string): Promise<void> => {
    if (cancelPromise) return cancelPromise;
    canceled = true; cancelPromise = cleanupOnce();
    emitTerminalOnce({ event: "error", message: redactSDKError(reason) });
    return cancelPromise;
  };
  const abort = async (runAbort: () => Promise<void>): Promise<void> => {
    if (canceled) return;
    abortIntent = true;
    try { await runAbort(); } finally { await cleanupOnce(); }
  };
  return { markAbortIntent: () => { abortIntent = true; }, isAbortIntent: () => abortIntent,
    classifyCompletion: (e) => classifyQueryCompletion(abortIntent, e), emitTerminalOnce, cancel, abort, isCanceled: () => canceled };
}

/** terminalErrorEvent maps a query-level error to its terminal NDJSON event.
 * SessionResumeMissingError carries the structured code the Go layer maps to
 * its cold-resume sentinel; billing errors keep the translated message. */
export function terminalErrorEvent(err: unknown): OutEvent {
  if (err instanceof SessionResumeMissingError) {
    return { event: "error", code: SESSION_RESUME_MISSING, message: redactSDKError(err.message) };
  }
  const rawErrMsg = err instanceof Error ? err.message : String(err);
  const userFriendlyMsg = isBillingError(rawErrMsg)
    ? "Provider sem créditos suficientes. Troque o modelo com /model ou adicione créditos."
    : rawErrMsg;
  return { event: "error", message: redactSDKError(userFriendlyMsg) };
}

export function emitQueryFailureTerminal(lifecycle: QueryCancellationLifecycle, err: unknown, log?: (raw: string) => void): void {
  const rawErrMsg = err instanceof Error ? err.message : String(err);
  if (!lifecycle.emitTerminalOnce(terminalErrorEvent(err))) return;
  if (log) log(rawErrMsg);
}

// ── Handle a single query command ────────────────────────────────────────────

async function handleQuery(req: Request): Promise<void> {
  const reqId = req.request_id || "";
  const opts = req.options;
  const chatID = opts?.chat_id || opts?.security?.chat_id || 0;
  const threadID = opts?.thread_id ?? opts?.security?.thread_id ?? 0;
  const userID = opts?.user_id ?? opts?.security?.user_id ?? 0;
  const cKey = chatKey(chatID, threadID, userID);
  const sessionOwner = claimChatSessionOwner(cKey);
  const emitReq = (obj: OutEvent) => emit({ ...obj, request_id: reqId });

  // Request-local telemetry state: never shared between requests or with
  // handleCompactSession. Pruned/cleared in the finally below.
  const toolDurations = new ToolDurationTracker();
  let compactionStartAt: number | undefined;
  let compactionEndObserved = false;

  // Operational log: IDs and non-sensitive configuration only — never the
  // prompt text.
  redactedLog(
    `query start — rid=${reqId} chat=${chatID} thread=${threadID} user=${userID} provider=${opts?.provider ?? "default"} model=${opts?.model ?? "default"} resume=${opts?.resume ?? "none"}`,
  );

  const timeoutMs = 30 * 60 * 1000;
  let timeout: ReturnType<typeof setTimeout> | undefined;
  let canceled = false;
  let terminalEmitted = false;
  let turnCount = 0;
  let usageBefore: SessionUsageSnapshot | undefined;
  let session: Awaited<ReturnType<typeof createPiSession>>["session"] | undefined;
  let healthTimer: ReturnType<typeof setInterval> | undefined;
  const startedAt = Date.now();
  const sessionLifecycle = createBridgeSessionRequestLifecycle();
  let activeRequest: ActiveRequest | undefined;
  const queryLifecycle = createQueryCancellationLifecycle({
    emitTerminal: (event) => { terminalEmitted = true; emitReq(event); },
    cleanup: () => Promise.all([cleanupChatSession(cKey, sessionOwner), sessionLifecycle.cancel()]).then(() => undefined),
    release: () => { if (activeRequest && activeRequests.get(reqId) === activeRequest) activeRequests.delete(reqId); },
  });

  const emitTerminalError = (message: string): void => {
    queryLifecycle.emitTerminalOnce({ event: "error", message: redactSDKError(message) });
  };

  const cancelActive = async (reason: string): Promise<void> => {
    if (canceled) return;
    canceled = true;
    redactedLog(`query cancel — rid=${reqId} reason=${reason}`);
    await queryLifecycle.cancel(reason);
  };

  activeRequest = { cancel: cancelActive, abort: queryLifecycle.abort };
  activeRequests.set(reqId, activeRequest);
  timeout = setTimeout(async () => {
    redactedLog(`query timeout — rid=${reqId} no result after 30 minutes`);
    await cancelActive("query timeout: no result after 30 minutes");
  }, timeoutMs);

  try {
    // Clean up any existing session for this chat
    await cleanupChatSession(cKey);
    if (canceled || !ownsChatSession(cKey, sessionOwner)) {
      throw new Error("request canceled");
    }

    // Compute effective tools before session creation so we can report
    // the full list (including extension tools like mcp, code_search, etc.)
    // even if the PI SDK's getActiveToolNames() returns a stale/incomplete
    // set (see lessons/pi-sdk-extension-tools-must-survive-allowlist.md).
    const effectiveToolNames = translateAllowedTools(
      opts?.allowed_tools,
      opts?.disallowed_tools,
    ) ?? [];

    const piSession = await sessionLifecycle.createSession(() => createPiSession(opts));
    const liveSession = piSession.session;
    session = liveSession;
    if (canceled || !ownsChatSession(cKey, sessionOwner)) {
      await disposeBridgeSession(liveSession);
      throw new Error("request canceled");
    }
    await sessionLifecycle.bindSession(liveSession);
    if (canceled || !ownsChatSession(cKey, sessionOwner)) {
      // This request became stale while extension binding was pending. It
      // never owned chatSessions, so dispose this exact session directly;
      // key-only cleanup could remove the replacement session.
      await disposeBridgeSession(liveSession);
      throw new Error("request canceled");
    }

    const sessionID = liveSession.sessionId;
    lastSessionID = sessionID;
    rememberSession(sessionID, { id: sessionID, file: liveSession.sessionFile });

    // Extension tools register asynchronously after bindExtensions. Wait for
    // the allowed subset before the first turn; without this, the model can be
    // started with a partial registry (observed with web_search/fetch_content
    // and the ai-memory tools).
    const expectedExtensionTools = [
      "web_search",
      "fetch_content",
      "memory_query",
      "memory_write_page",
    ].filter((name) => effectiveToolNames.includes(name));
    const piActive = await waitForRegisteredTools(
      liveSession as unknown as RegisteredToolSession,
      expectedExtensionTools,
    );
    if (canceled || !ownsChatSession(cKey, sessionOwner)) {
      await disposeBridgeSession(liveSession);
      throw new Error("request canceled");
    }
    const missingExtensionTools = expectedExtensionTools.filter(
      (name) => !piActive.includes(name),
    );
    if (missingExtensionTools.length > 0) {
      redactedLog(
        `extension tools missing after wait — rid=${reqId} missing=[${missingExtensionTools.join(",")}] registered=[${piActive.join(",")}]`,
      );
    }
    const hasMcpProxy = effectiveToolNames.includes("mcp");
    const hasWebSearch = effectiveToolNames.includes("web_search");
    const profile = opts?.security?.profile ?? "none";
    redactedLog(
      `session tools — rid=${reqId} profile=${profile} ` +
      `active=[${effectiveToolNames.join(",")}] ` +
      `pi_active=[${piActive.join(",")}] ` +
      `mcp_proxy=${hasMcpProxy ? "on" : "off"} web_search=${hasWebSearch ? "on" : "off"}`,
    );

    emitReq({
      event: "system",
      session_id: sessionID,
      session_file: liveSession.sessionFile,
      tools: effectiveToolNames,
      model: liveSession.model ? `${liveSession.model.provider}/${liveSession.model.id}` : "",
    });

    // Set up persistent subscription for this session
    // Counts events for health diagnostics (logged after 30s of silence).
    let lastEventTime = Date.now();
    // Provider-wait tracking: when the current turn started and whether its
    // first chunk already arrived. Silence before that chunk is prefill, not a
    // stalled model (see healthDecisionFor). Seeded now so the initial window
    // is covered even if the first turn_start is missed.
    let turnStartedAt: number | undefined = Date.now();
    let turnFirstChunkSeen = false;
    const markFirstChunk = (): void => {
      if (turnFirstChunkSeen) return;
      turnFirstChunkSeen = true;
      if (turnStartedAt !== undefined) {
        const waited = measuredElapsed(turnStartedAt, Date.now());
        if (waited !== undefined && waited >= 1_000) {
          redactedLog(`provider first chunk after ${Math.round(waited / 1000)}s (rid=${reqId})`);
        }
      }
    };
    const rawUnsubPersistent = liveSession.subscribe((event) => {
      try {
        if (terminalEmitted) return;
        const sdkEvent = event as any;
        const rid = safeRequestID(chatSessions.get(cKey)?.currentReqId || reqId);
        const eReq = (obj: OutEvent) => emit({ ...obj, request_id: rid });

        switch (sdkEvent?.type) {
          // lastEventTime is only updated on content-producing events so lifecycle
          // events (turn_start/end, compactions, retries) don't mask real stalls.
          case "message_update": {
            lastEventTime = Date.now();
            markFirstChunk();
            const update = sdkEvent.assistantMessageEvent;
            if (update?.type === "text_delta" && typeof update.delta === "string") {
              eReq({ event: "assistant", text: sanitizeBridgeText(update.delta, MAX_EVENT_TEXT_RUNES) });
            }
            break;
          }
          case "tool_execution_start": {
            lastEventTime = Date.now();
            markFirstChunk();
            const safeName = safeLabel(sdkEvent.toolName, "tool");
            const safeID = toolDurations.start(sdkEvent.toolCallId, Date.now(), safeName);
            redactedLog(`tool: ${safeName} id=${safeID} rid=${rid}`);
            eReq({
              event: "tool_use",
              // Keep the legacy id field while adding the explicit field used
              // by Go to pair the safe start/result identifiers.
              id: safeID,
              tool_call_id: safeID,
              name: safeName,
              input: sanitizeToolInput(sdkEvent.args),
            });
            break;
          }
          case "tool_execution_end": {
            lastEventTime = Date.now();
            markFirstChunk();
            const pair = toolDurations.endWithID(sdkEvent.toolCallId);
            const safeID = pair?.toolCallID ?? safeToolCallID(sdkEvent.toolCallId);
            // duration_ms is telemetry only: never add command, args/raw result.
            // tool_call_id is a safe request-local correlation digest;
            // duration_measured marks an observed start/end pair.
            eReq({
              event: "tool_result",
              content: textFromContent(sdkEvent.result?.content),
              tool_call_id: safeID,
              ...(pair
                ? { duration_measured: true, duration_ms: pair.durationMs }
                : {}),
            });
            break;
          }
          case "agent_start":
            eReq({ event: "agent_start" });
            break;
          case "agent_end":
            eReq({ event: "agent_end" });
            break;
          case "turn_start":
            // A new turn means a new provider request: from here until the
            // first chunk the silence is prefill (provider_wait), not a stall.
            turnStartedAt = Date.now();
            turnFirstChunkSeen = false;
            eReq({ event: "turn_start" });
            break;
          case "turn_end":
            turnCount = Math.min(turnCount + 1, MAX_COUNTER_VALUE);
            eReq({ event: "turn_end" });
            break;
          case "auto_retry_start":
            eReq({
              event: "auto_retry_start",
              attempt: boundedCounter(sdkEvent.attempt),
              max_attempts: boundedCounter(sdkEvent.maxAttempts),
              error: safeLabel(sdkEvent.errorMessage, "unknown"),
            });
            break;
          case "auto_retry_end":
            eReq({
              event: "auto_retry_end",
              success: sdkEvent.success === true,
              attempt: boundedCounter(sdkEvent.attempt),
              error: safeLabel(sdkEvent.finalError, "unknown"),
            });
            break;
          case "compaction_start":
            if (compactionStartAt === undefined) {
              compactionStartAt = Date.now();
              compactionEndObserved = false;
              eReq({ event: "compaction_start", reason: compactionReason(sdkEvent.reason) });
            }
            break;
          case "compaction_end": {
            if (compactionEndObserved) break;
            compactionEndObserved = true;
            const result = sdkEvent.result as Record<string, unknown> | undefined;
            const tokensBefore = boundedCounter(result?.tokensBefore) ?? 0;
            const tokensAfter = boundedCounter(result?.estimatedTokensAfter);
            const durationMs = measuredElapsed(compactionStartAt);
            compactionStartAt = undefined;
            eReq(compactionEndPayload({
              reason: compactionReason(sdkEvent.reason),
              tokensBefore,
              success: !!result && sdkEvent.aborted !== true && typeof sdkEvent.errorMessage !== "string",
              errored: !result || sdkEvent.aborted === true || typeof sdkEvent.errorMessage === "string",
              tokensAfter,
              durationMs,
            }));
            break;
          }
          default:
            break;
        }
      } catch (err: unknown) {
        // A malformed SDK callback must not tear down the persistent
        // subscription or kill the Bridge process. Emit only a bounded log.
        redactedLog(`malformed SDK event ignored: ${err instanceof Error ? err.message : String(err)}`);
      }
    });

    // Unsubscribe wrapper: the persistent subscription outlives this request
    // (session stays alive for steer/followUp), so tearing it down must also
    // drop the request-local telemetry state captured by its closure.
    const unsubPersistent = () => {
      toolDurations.clear();
      compactionStartAt = undefined;
      compactionEndObserved = false;
      rawUnsubPersistent();
    };

    // Health check: monitor for stalls during active query.
    // Tool-aware: while a tool is executing, its silence is not a model stall.
    //   - tool_running every tick proves the tool is alive (progress, live-only)
    //   - tool_slow once per tool beyond TOOL_SLOW_WARN_MS (honest warning)
    //   - stall/steer only when no tool is in flight (model genuinely silent)
    // Stall/steer NDJSON events are telemetry only (source=bridge_health);
    // they are never user-facing text and never carry the steer payload.
    let stallSteerSent = false;
    let stallUrgentSent = false;
    let toolSlowWarnedFor: string | null = null;
    healthTimer = setInterval(() => {
      if (terminalEmitted || canceled) {
        clearInterval(healthTimer);
        return;
      }
      const now = Date.now();
      const silent = now - lastEventTime;
      const inflight = toolDurations.inflight(now);
      const inflightID = inflight?.toolCallID ?? null;
      // True while the provider still owes us the first chunk of this turn.
      const awaitingFirstChunk = turnStartedAt !== undefined && !turnFirstChunkSeen;

      // A different (or finished) tool resets the once-per-tool slow warning.
      if (toolSlowWarnedFor !== null && toolSlowWarnedFor !== inflightID) {
        toolSlowWarnedFor = null;
      }

      // Resumed activity — an in-flight tool (silence belongs to the command)
      // or a provider still prefilling (silence belongs to the request) —
      // clears the stall escalation flags.
      if (silent < 30_000 || inflight || awaitingFirstChunk) {
        stallSteerSent = false;
        stallUrgentSent = false;
      }
      if (silent >= 30_000 && !inflight) {
        // Prefill and model silence look identical on the wire but mean
        // different things: keep the log honest about which one this is.
        redactedLog(
          awaitingFirstChunk
            ? `provider wait: no first chunk yet after ${Math.round(silent / 1000)}s (rid=${reqId})`
            : `streaming stall: no PI SDK events for ${Math.round(silent / 1000)}s (rid=${reqId})`,
        );
      }

      const decision = healthDecisionFor({
        silentMs: silent,
        inflight,
        awaitingFirstChunk,
        stallWarningSent: stallSteerSent,
        stallUrgentSent: stallUrgentSent,
        toolSlowWarned: toolSlowWarnedFor !== null,
      });

      if (decision.toolRunning) {
        emitReq({
          event: "tool_running",
          tool_call_id: decision.toolRunning.toolCallID,
          name: decision.toolRunning.name,
          elapsed_ms: boundedElapsedMs(decision.toolRunning.elapsedMs),
          source: "bridge_health",
        });
      }
      if (decision.providerWaitMs !== undefined) {
        // Live-only progress: the provider is computing (prefill / slow
        // model). Never persisted, never a stall, never a steer.
        emitReq({
          event: "provider_wait",
          elapsed_ms: boundedElapsedMs(decision.providerWaitMs),
          source: "bridge_health",
        });
      }
      if (decision.toolSlow && inflight) {
        toolSlowWarnedFor = inflight.toolCallID;
        redactedLog(
          `tool slow: ${inflight.name} running for ${Math.round(inflight.elapsedMs / 1000)}s (rid=${reqId})`,
        );
        emitReq({
          event: "tool_slow",
          tool_call_id: inflight.toolCallID,
          name: inflight.name,
          elapsed_ms: boundedElapsedMs(inflight.elapsedMs),
          source: "bridge_health",
        });
      }
      if (decision.stall === "warning") {
        stallSteerSent = true;
        emitReq({
          event: "stall",
          severity: "warning",
          silent_ms: silent,
          source: "bridge_health",
        });
      }
      if (decision.stall === "urgent") {
        stallUrgentSent = true;
        emitReq({
          event: "stall",
          severity: "urgent",
          silent_ms: silent,
          source: "bridge_health",
        });
      }
      if (decision.steer === "warning") {
        try {
          liveSession.steer(
            "Continue please. You have been silent for over a minute. " +
            "If you have finished your current task, present your findings."
          ).then(() => {
            // Telemetry only when the steer was actually delivered; a failed
            // steer must not be recorded as if it happened (timeline honesty).
            emitReq({
              event: "steer",
              severity: "warning",
              silent_ms: silent,
              source: "bridge_health",
            });
            redactedLog(`stall steer sent at ${Math.round(silent / 1000)}s (rid=${reqId})`);
          }).catch((err: unknown) => {
            redactedLog(`stall steer failed: ${err instanceof Error ? err.message : String(err)}`);
          });
        } catch (err: unknown) {
          redactedLog(`stall steer failed (sync): ${err instanceof Error ? err.message : String(err)}`);
        }
      }
      if (decision.steer === "urgent") {
        try {
          liveSession.steer(
            "You have been silent for over 2 minutes. " +
            "Stop your current activity and present a summary of what you have done so far."
          ).then(() => {
            emitReq({
              event: "steer",
              severity: "urgent",
              silent_ms: silent,
              source: "bridge_health",
            });
            redactedLog(`stall urgent steer sent at ${Math.round(silent / 1000)}s (rid=${reqId})`);
          }).catch((err: unknown) => {
            redactedLog(`stall urgent steer failed: ${err instanceof Error ? err.message : String(err)}`);
          });
        } catch (err: unknown) {
          redactedLog(`stall urgent steer failed (sync): ${err instanceof Error ? err.message : String(err)}`);
        }
      }
    }, HEALTH_TICK_MS);

    // Register security tool_call hook if enabled.
    // Uses session.agent.beforeToolCall (PI SDK hook that can block tools) rather than
    // the non-existent session.on("tool_call") — the Agent class exposes beforeToolCall
    // as a direct property, and AgentSession._installAgentToolHooks() already sets it for
    // the extension runner. We wrap the existing hook to chain security before extensions.
    let unsubHook: (() => void) | undefined;
    if (opts?.security?.enabled) {
      unsubHook = installSecurityHook(liveSession.agent, opts.security!);
    }

    // Store the chat session
    const cs: ChatSessionState = {
      session: liveSession,
      owner: sessionOwner,
      sessionId: sessionID,
      sessionFile: liveSession.sessionFile,
      currentReqId: reqId,
      cwd: opts?.cwd || process.cwd(),
      unsubPersistent,
      unsubHook,
      createdAt: Date.now(),
    };
    if (!registerSessionIfOwner(chatSessionOwners, chatSessions, cKey, sessionOwner, cs)) {
      await disposeBridgeSession(liveSession);
      throw new Error("request canceled");
    }

    // Re-check cancel after storing — guards race between session setup and cancel
    if (canceled || !ownsChatSession(cKey, sessionOwner)) {
      const current = chatSessions.get(cKey);
      if (current?.session === liveSession && current.owner === sessionOwner) {
        await cleanupChatSession(cKey, sessionOwner);
      } else {
        await disposeBridgeSession(liveSession);
      }
      throw new Error("request canceled");
    }

    // Baseline for per-execution metrics: capture right before the user
    // prompt so cumulative session counters from resumed runs are excluded.
    // A failed snapshot stays unknown rather than aborting the query.
    try {
      usageBefore = snapshotSessionUsage(liveSession.getSessionStats());
    } catch {
      usageBefore = undefined;
    }

    try {
      const images = opts?.images;
      const imageBlocks = buildImageContents(images, reqId, "query");
      if (images && images.length > 0 && imageBlocks.length > 0) {
        const contentBlocks: Array<TextContent | ImageContent> = [{ type: "text", text: req.prompt }];
        contentBlocks.push(...imageBlocks);
        await liveSession.sendUserMessage(contentBlocks);
      } else if (images && images.length > 0) {
        // All attachments were skipped (logged above) — send text only so
        // the turn still progresses instead of stalling.
        await liveSession.sendUserMessage([{ type: "text", text: req.prompt }]);
      } else {
        await liveSession.prompt(req.prompt, { source: "rpc" });
      }
    } finally {
      // Keep subscription alive — session stays for steer/followUp/abort
      // Only clean up if canceled (disposed via cancelActive or canceled guard)
    }

    // Check for PI SDK error state after prompt completes.
    // The SDK clears state.errorMessage at run start, so we also check:
    // 1. state.errorMessage (set during current run failures)
    // 2. Last message stopReason (set on API errors)
    // 3. Heuristic: 0 tokens with work claimed = silent failure
    if (!terminalEmitted && !canceled) {
      const stats = liveSession.getSessionStats();
      const piError = liveSession.state.errorMessage;
      const lastMessages = liveSession.state.messages ?? [];
      let stopReason: string | undefined;
      let lastErrorMsg: string | undefined;
      if (lastMessages.length > 0) {
        const lastMsg = lastMessages[lastMessages.length - 1];
        if (lastMsg.role === "assistant") {
          stopReason = (lastMsg as any).stopReason;
          lastErrorMsg = (lastMsg as any).errorMessage;
        }
      }
      const decision = queryLifecycle.classifyCompletion({
        piError,
        stopReason,
        lastErrorMsg,
        zeroTokens: stats.tokens.input === 0 && stats.tokens.output === 0 && stats.cost === 0,
        turnCount,
        assistantMessages: stats.assistantMessages,
      });
      if (decision.errorMessage) {
        redactedLog(`query PI SDK error: rid=${reqId} stopReason=${stopReason ?? "unknown"} ${decision.errorMessage}`);
        emitTerminalError(decision.errorMessage);
      } else if (decision.intentionalAbort) {
        emitTerminalError("request canceled");
      }
    }

    if (!terminalEmitted && !canceled) {
      const stats = liveSession.getSessionStats();
      const content = liveSession.getLastAssistantText() ?? "";
      const executionMetrics = executionMetricsForRequest(
        usageBefore,
        snapshotSessionUsage(stats),
        turnCount,
      );
      queryLifecycle.emitTerminalOnce({
        event: "result",
        content,
        cost_usd: stats.cost,
        session_id: sessionID,
        session_file: liveSession.sessionFile,
        duration_ms: Date.now() - startedAt,
        num_turns: turnCount || stats.assistantMessages,
        input_tokens: stats.tokens.input,
        output_tokens: stats.tokens.output,
        ...(executionMetrics ? { execution_metrics: executionMetrics } : {}),
      });

      // Start idle timer — session stays alive for subsequent steer/followUp/abort
      const currentCs = chatSessions.get(cKey);
      if (currentCs?.owner === sessionOwner) {
        startIdleTimer(currentCs, cKey);
      }
    }
  } catch (err: unknown) {
    // Remove a failed session whether setup stopped before storage or failed
    // after it was stored. Never clean a newer replacement for this request.
    if (session) {
      const current = chatSessions.get(cKey);
      if (current?.session === session && current.owner === sessionOwner && ownsChatSession(cKey, sessionOwner)) {
        await cleanupChatSession(cKey, sessionOwner);
      } else {
        // The request may have been superseded after it lost ownership. Do
        // not use key-only cleanup here: the key may now address a newer
        // session, or no session may have been registered at all.
        await disposeBridgeSession(session);
      }
    }
    if (!terminalEmitted) emitQueryFailureTerminal(queryLifecycle, err, (raw) => redactedLog(`query error: rid=${reqId} ${raw}`));
  } finally {
    if (timeout) clearTimeout(timeout);
    if (healthTimer) clearInterval(healthTimer);
    if (activeRequests.get(reqId) === activeRequest) activeRequests.delete(reqId);
    // Request-local telemetry cleanup: drop ALL tool duration state and the
    // compaction marker so nothing outlives this request (prune would leave
    // leaked starts behind for the persistent subscription to observe).
    toolDurations.clear();
    compactionStartAt = undefined;
    sessionLifecycle.markSessionCreationComplete();
    if (!chatSessions.has(cKey) && ownsChatSession(cKey, sessionOwner)) {
      chatSessionOwners.delete(cKey);
    }
    // Session is NOT disposed here when stored — it stays in chatSessions for steer/followUp/abort
  }
}

// ── Image attachments ─────────────────────────────────────────────────
// Converts Go-side image attachments to PI SDK image blocks, skipping
// entries without inline data. Shared by query, steer and follow-up so a
// concurrent image message (steer/follow-up) carries the same bytes as an
// idle one instead of degrading to text-only.
function buildImageContents(images: ImageAttachment[] | undefined, reqId: string, context: string): ImageContent[] {
  const blocks: ImageContent[] = [];
  if (!images) {
    return blocks;
  }
  for (const img of images) {
    if (!img.data || !img.media_type) {
      redactedLog(`${context} image skipped: missing inline data or media type rid=${reqId}`);
      continue;
    }
    blocks.push({
      type: "image",
      data: img.data,
      mimeType: img.media_type,
    });
  }
  return blocks;
}

// ── Handle steer command ────────────────────────────────────
async function handleSteer(req: Request): Promise<void> {
  const reqId = req.request_id || "";
  const chatID = req.options?.chat_id || req.options?.security?.chat_id || 0;
  const threadID = req.options?.thread_id ?? req.options?.security?.thread_id ?? 0;
  const userID = req.options?.user_id ?? req.options?.security?.user_id ?? 0;
  const cKey = chatKey(chatID, threadID, userID);
  const emitReq = (obj: OutEvent) => emit({ ...obj, request_id: reqId });

  const cs = chatSessions.get(cKey);
  if (!cs) {
    emitReq({ event: "result", content: "no active session" });
    return;
  }

  clearTimeout(cs.idleTimer);
  redactedLog(`steer — rid=${reqId} chat=${chatID} thread=${threadID} user=${userID}`);

  try {
    const imageBlocks = buildImageContents(req.options?.images, reqId, "steer");
    if (imageBlocks.length > 0) {
      await cs.session.steer(req.prompt, imageBlocks);
    } else {
      await cs.session.steer(req.prompt);
    }
    emitReq({ event: "result", content: "steer queued" });
  } catch (err: unknown) {
    const errMsg = err instanceof Error ? err.message : String(err);
    redactedLog(`steer error: rid=${reqId} ${errMsg}`);
    emitReq({ event: "error", message: redactSDKError(errMsg) });
  } finally {
    startIdleTimer(cs, cKey);
  }
}

// ── Handle follow-up command ────────────────────────────────
// Validation and the SDK call have no await between them: replacing a session
// after Go validated its owner must never redirect a document to another run.
export async function queueTargetedFollowUp<T extends {
  currentReqId: string;
  cwd: string;
  session: { followUp(prompt: string): ReturnType<PiAgentSession["followUp"]> };
}>(sessions: ReadonlyMap<string, T>, key: string, targetRequestID: string, cwd: string, prompt: string): Promise<void> {
  const target = sessions.get(key);
  if (!target || !cwd || target.currentReqId !== targetRequestID || target.cwd !== cwd) {
    throw new Error("document target session or project changed; resend the document");
  }
  const disposition = await target.session.followUp(prompt);
  if (disposition !== "queued") {
    throw new Error("document follow-up was not queued; resend the document");
  }
}

/** Typed outcome of one follow-up delivery attempt (AUR-002). Only "queued"
 * is a queue confirmation; result prose alone never confirms. */
export type FollowUpDelivery =
  | { status: "no_active_session" }
  | { status: "queued" }
  | { status: "error"; message: string };

export interface FollowUpInput {
  prompt: string;
  images?: ImageContent[];
  targetRequestID?: string;
  cwd?: string;
}

/** Structural session target required for follow-up delivery. ChatSessionState
 * satisfies this; tests use minimal fakes. */
export interface FollowUpTarget {
  session: { followUp(prompt: string, images?: ImageContent[]): Promise<"queued" | "handled"> };
  currentReqId: string;
  cwd: string;
}

/** deliverFollowUp performs one follow-up delivery and returns its typed
 * outcome. Targeted document deliveries reuse queueTargetedFollowUp's strict
 * request/cwd match; every delivery requires the SDK's "queued" disposition
 * before reporting queued. A missing session key is a typed
 * no_active_session (or a hard error when the follow-up was targeted). */
export async function deliverFollowUp(
  sessions: ReadonlyMap<string, FollowUpTarget>,
  key: string,
  input: FollowUpInput,
): Promise<FollowUpDelivery> {
  const target = sessions.get(key);
  if (!target) {
    if (input.targetRequestID) {
      return { status: "error", message: "document target session is no longer active; resend the document" };
    }
    return { status: "no_active_session" };
  }
  try {
    if (input.targetRequestID) {
      await queueTargetedFollowUp(sessions, key, input.targetRequestID, input.cwd || "", input.prompt);
    } else if ((input.images?.length ?? 0) > 0) {
      const disposition = await target.session.followUp(input.prompt, input.images);
      if (disposition !== "queued") {
        return { status: "error", message: "follow-up was not queued; resend the message" };
      }
    } else {
      const disposition = await target.session.followUp(input.prompt);
      if (disposition !== "queued") {
        return { status: "error", message: "follow-up was not queued; resend the message" };
      }
    }
    return { status: "queued" };
  } catch (err: unknown) {
    const errMsg = err instanceof Error ? err.message : String(err);
    return { status: "error", message: errMsg };
  }
}

/** followUpReplyEvent maps a typed delivery to its NDJSON event. The legacy
 * prose stays for old callers; follow_up_status is the only field the Go
 * caller may use to confirm queueing. */
export function followUpReplyEvent(delivery: FollowUpDelivery): OutEvent {
  switch (delivery.status) {
    case "queued":
      return { event: "result", content: "follow-up queued", follow_up_status: "queued" };
    case "no_active_session":
      return { event: "result", content: "no active session", follow_up_status: "no_active_session" };
    default:
      return { event: "error", message: redactSDKError(delivery.message) };
  }
}

async function handleFollowUp(req: Request): Promise<void> {
  const reqId = req.request_id || "";
  const chatID = req.options?.chat_id || req.options?.security?.chat_id || 0;
  const threadID = req.options?.thread_id ?? req.options?.security?.thread_id ?? 0;
  const userID = req.options?.user_id ?? req.options?.security?.user_id ?? 0;
  const cKey = chatKey(chatID, threadID, userID);
  const emitReq = (obj: OutEvent) => emit({ ...obj, request_id: reqId });

  const cs = chatSessions.get(cKey);
  if (!cs) {
    // A follow-up with no active session is a typed outcome, never prose
    // that the Go caller could mistake for a queue confirmation.
    emitReq(req.target_request_id
      ? { event: "error", message: "document target session is no longer active; resend the document" }
      : followUpReplyEvent({ status: "no_active_session" }));
    return;
  }

  clearTimeout(cs.idleTimer);
  redactedLog(`followUp — rid=${reqId} chat=${chatID} thread=${threadID} user=${userID}`);

  try {
    const imageBlocks = buildImageContents(req.options?.images, reqId, "followUp");
    const delivery = await deliverFollowUp(chatSessions, cKey, {
      prompt: req.prompt,
      images: imageBlocks,
      targetRequestID: req.target_request_id,
      cwd: req.options?.cwd || "",
    });
    if (delivery.status === "error") {
      redactedLog(`followUp error: rid=${reqId} ${delivery.message}`);
    }
    emitReq(followUpReplyEvent(delivery));
  } catch (err: unknown) {
    const errMsg = err instanceof Error ? err.message : String(err);
    redactedLog(`followUp error: rid=${reqId} ${errMsg}`);
    emitReq({ event: "error", message: redactSDKError(errMsg) });
  } finally {
    startIdleTimer(cs, cKey);
  }
}

// ── Handle abort command ────────────────────────────────────
export async function handleAbort(req: Request): Promise<void> {
  const reqId = req.request_id || "";
  const chatID = req.options?.chat_id || req.options?.security?.chat_id || 0;
  const threadID = req.options?.thread_id ?? req.options?.security?.thread_id ?? 0;
  const userID = req.options?.user_id ?? req.options?.security?.user_id ?? 0;
  const cKey = chatKey(chatID, threadID, userID);
  const emitReq = (obj: OutEvent) => emit({ ...obj, request_id: reqId });

  const cs = chatSessions.get(cKey);
  if (!cs || !req.target_request_id || cs.currentReqId !== req.target_request_id) {
    emitReq({ event: "result", content: "no active session" });
    return;
  }

  redactedLog(`abort — rid=${reqId} chat=${chatID} thread=${threadID} user=${userID}`);
  const active = activeRequests.get(cs.currentReqId);

  try {
    if (active?.abort) {
      await active.abort(() => cs.session.abort());
    } else {
      await cs.session.abort();
    }
    emitReq({ event: "result", content: "session aborted" });
  } catch (err: unknown) {
    const errMsg = err instanceof Error ? err.message : String(err);
    redactedLog(`abort error: rid=${reqId} ${errMsg}`);
    emitReq({ event: "error", message: redactSDKError(errMsg) });
  } finally {
    if (!active?.abort) await cleanupChatSession(cKey, cs.owner);
  }
}

// ── Handle get-state command ────────────────────────────────
async function handleGetState(req: Request): Promise<void> {
  const reqId = req.request_id || "";
  const chatID = req.options?.chat_id || req.options?.security?.chat_id || 0;
  const threadID = req.options?.thread_id ?? req.options?.security?.thread_id ?? 0;
  const userID = req.options?.user_id ?? req.options?.security?.user_id ?? 0;
  const cKey = chatKey(chatID, threadID, userID);
  const emitReq = (obj: OutEvent) => emit({ ...obj, request_id: reqId });

  const cs = chatSessions.get(cKey);
  if (!cs) {
    emitReq({ event: "result", content: JSON.stringify({ is_streaming: false, pending_count: 0, session_id: "" }) });
    return;
  }

  emitReq({
    event: "result",
    content: JSON.stringify({
      is_streaming: cs.session.isStreaming,
      pending_count: cs.session.pendingMessageCount,
      session_id: cs.sessionId,
    }),
  });
}

// ── Handle get-session-stats command ───────────────────────────────────────
export interface GetSessionStatsLifecycleDeps<TSession> {
  createSession: () => Promise<TSession>;
  bindSession: (session: TSession) => Promise<void>;
  readStats: (session: TSession) => Promise<string>;
  disposeSession: (session: TSession) => Promise<void>;
  emit: (event: OutEvent) => void;
  requestId?: string;
}
export interface GetSessionStatsRequestLifecycle {
  run(): Promise<void>;
  cancel(reason?: string): Promise<void>;
  isCanceled(): boolean;
}
export interface GetSessionStatsRequestRegistration { release(): void; }

function statsErrorMessage(err: unknown): string { return err instanceof Error ? err.message : String(err); }

async function safeDisposeStatsSession<TSession>(session: TSession, dispose: (session: TSession) => Promise<void>, requestId?: string): Promise<void> {
  try { await dispose(session); }
  catch (err: unknown) {
    const rid = requestId ? ` rid=${requestId}` : "";
    redactedLog(`get-session-stats dispose failed:${rid} ${statsErrorMessage(err)}`);
  }
}
export function createGetSessionStatsRequestLifecycle<TSession>(
  deps: GetSessionStatsLifecycleDeps<TSession>,
): GetSessionStatsRequestLifecycle {
  let canceled = false, started = false, terminalEmitted = false, disposed = false;
  let session: TSession | undefined, cancelPromise: Promise<void> | undefined;
  let resolveRunDone!: () => void;
  const captureRunDone = (resolve: () => void): void => { resolveRunDone = resolve; };
  const runDone = new Promise<void>(captureRunDone);
  const emitOnce = (event: OutEvent): void => { if (!canceled && !terminalEmitted) { terminalEmitted = true; deps.emit(event); } };
  const disposeTracked = async (): Promise<void> => {
    if (session === undefined || disposed) return;
    disposed = true;
    await safeDisposeStatsSession(session, deps.disposeSession, deps.requestId);
  };
  const reportFailure = (err: unknown): void => {
    if (canceled) return;
    const message = statsErrorMessage(err);
    redactedLog(`get-session-stats error:${deps.requestId ? ` rid=${deps.requestId}` : ""} ${message}`);
    emitOnce({ event: "error", message: redactSDKError(message) });
  };
  const run = async (): Promise<void> => {
    started = true;
    try {
      await Promise.resolve();
      if (canceled) return;
      const created = await deps.createSession();
      session = created;
      if (canceled) return;
      await deps.bindSession(created);
      if (canceled) return;
      const content = await deps.readStats(created);
      if (canceled) return;
      emitOnce({ event: "result", content });
    } catch (err: unknown) { reportFailure(err); }
    finally { await disposeTracked(); resolveRunDone(); }
  };
  const cancel = (_reason?: string): Promise<void> => {
    canceled = true;
    cancelPromise ??= started ? runDone : Promise.resolve();
    return cancelPromise;
  };
  return { run, cancel, isCanceled: () => canceled };
}
function sessionStatsPayload(session: PiAgentSession): string {
  const stats = session.getSessionStats();
  const usage = stats.contextUsage;
  return JSON.stringify({
    session_file: stats.sessionFile, session_id: stats.sessionId,
    user_messages: stats.userMessages, assistant_messages: stats.assistantMessages,
    tool_calls: stats.toolCalls, tool_results: stats.toolResults,
    total_messages: stats.totalMessages, input_tokens: stats.tokens.input,
    output_tokens: stats.tokens.output, cache_read_tokens: stats.tokens.cacheRead,
    cache_write_tokens: stats.tokens.cacheWrite, total_tokens: stats.tokens.total,
    cost: stats.cost,
    // Current context size relative to the model window (not the
    // cumulative billing tokens above). -1 marks "unknown" so the Go side
    // never mistakes an unavailable estimate for an empty context.
    context_usage_pct: usage?.percent ?? -1, context_tokens: usage?.tokens ?? 0,
    context_window: usage?.contextWindow ?? 0,
  });
}
export function signalGetSessionStatsCancel(reqId: string, lifecycle: GetSessionStatsRequestLifecycle, reason: string): void {
  redactedLog(`get-session-stats cancel — rid=${reqId} reason=${reason}`);
  const logFailure = (err: unknown): void => { redactedLog(`get-session-stats cancel cleanup failed — rid=${reqId} ${statsErrorMessage(err)}`); };
  try { void lifecycle.cancel(reason).catch(logFailure); } catch (err: unknown) { logFailure(err); }
}
export function registerGetSessionStatsRequest(reqId: string, lifecycle: GetSessionStatsRequestLifecycle): GetSessionStatsRequestRegistration {
  let active: ActiveRequest;
  const cancel = (reason: string): Promise<void> => {
    signalGetSessionStatsCancel(reqId, lifecycle, reason);
    if (activeRequests.get(reqId) === active) activeRequests.delete(reqId);
    return Promise.resolve();
  };
  const release = (): void => { if (activeRequests.get(reqId) === active) activeRequests.delete(reqId); };
  active = { cancel };
  activeRequests.set(reqId, active);
  return { release };
}
async function handleGetSessionStats(req: Request): Promise<void> {
  const reqId = req.request_id || "";
  const emitReq = (obj: OutEvent) => emit({ ...obj, request_id: reqId });
  let lifecycle: GetSessionStatsRequestLifecycle | undefined;
  const isCanceled = (): boolean => lifecycle?.isCanceled() ?? false;
  lifecycle = createGetSessionStatsRequestLifecycle({
    createSession: () => createPiSession(req.options, isCanceled),
    bindSession: (created) => bindBridgeSessionExtensions(created.session),
    readStats: async (created) => sessionStatsPayload(created.session),
    disposeSession: (created) => disposeBridgeSession(created.session),
    emit: emitReq,
    requestId: reqId,
  });
  const registration = registerGetSessionStatsRequest(reqId, lifecycle);
  try { await lifecycle.run(); } finally { registration.release(); }
}

// ── Handle get-session-history command ─────────────────────────────────────

async function handleGetSessionHistory(req: Request): Promise<void> {
  const reqId = req.request_id || "";
  const emitReq = (obj: OutEvent) => emit({ ...obj, request_id: reqId });
  const opts = req.options;

  if (!opts?.resume) {
    emitReq({ event: "result", content: "[]" });
    return;
  }
  if (!existsSync(opts.resume)) {
    redactedLog(`get-session-history skipped missing resume=${redactSDKError(opts.resume)}`);
    emitReq({ event: "result", content: "[]" });
    return;
  }

  let session: Awaited<ReturnType<typeof createPiSession>>["session"] | undefined;
  try {
    const piSession = await createPiSession({ ...opts, continue: false });
    session = piSession.session;
    await bindBridgeSessionExtensions(session);
    const messages = session.state.messages ?? [];
    const history = sessionHistoryFromMessages(messages, 100);
    emitReq({ event: "result", content: JSON.stringify(boundSessionHistoryPayload(history)) });
  } catch (err: unknown) {
    const errMsg = err instanceof Error ? err.message : String(err);
    redactedLog(`get-session-history error: rid=${reqId} ${errMsg}`);
    emitReq({ event: "error", message: `get-session-history failed: ${redactSDKError(errMsg)}` });
  } finally {
    if (session) {
      await disposeBridgeSession(session);
    }
  }
}

// ── Handle compact-session command ────────────────────────────────────────

async function handleCompactSession(req: Request): Promise<void> {
  const reqId = req.request_id || "";
  const emitReq = (obj: OutEvent) => emit({ ...obj, request_id: reqId });

  let piSession: Awaited<ReturnType<typeof createPiSession>> | undefined;
  let session: Awaited<ReturnType<typeof createPiSession>>["session"] | undefined;
  let unsub: (() => void) | undefined;
  let canceled = false;
  let cancelPromise: Promise<void> | undefined;
  let resolveCompactDone!: () => void;
  const compactDone = new Promise<void>((resolve) => { resolveCompactDone = resolve; });
  const sessionLifecycle = createBridgeSessionRequestLifecycle();

  const cancelActive = async (reason: string): Promise<void> => {
    if (cancelPromise) return cancelPromise;
    canceled = true;
    redactedLog(`compact-session cancel — rid=${reqId} reason=${reason}`);
    cancelPromise = (async () => {
      if (session) {
        try {
          // compact() owns a distinct AbortController in the PI SDK. Calling
          // session.abort() only aborts the agent turn and can leave a manual
          // compaction waiting forever. abortCompaction() is the exact public
          // primitive for this operation; compact() then emits its terminal
          // compaction_end from its own catch/finally path.
          session.abortCompaction();
        } catch (err: unknown) {
          redactedLog(`compact-session abort failed: ${err instanceof Error ? err.message : String(err)}`);
        }
      } else {
        await sessionLifecycle.cancel();
      }
      // Do not acknowledge the cancel command until the compact operation has
      // reached its own terminal/finally path. The Go caller can then safely
      // fall back without an SDK mutation continuing in the background.
      await compactDone;
    })();
    return cancelPromise;
  };
  activeRequests.set(reqId, { cancel: cancelActive });

  // Request-local compaction timer: never shared with handleQuery or other
  // concurrent compact-session requests. Cleared in the finally below.
  let compactionStartAt: number | undefined;
  let terminalEmitted = false;
  let sdkCompactionStartObserved = false;
  let sdkCompactionEndObserved = false;

  const emitCompactionEndIfNeeded = (result: Record<string, unknown> | undefined, success: boolean): void => {
    if (!sdkCompactionStartObserved || sdkCompactionEndObserved) return;
    sdkCompactionEndObserved = true;
    const tokensBefore = boundedCounter(result?.tokensBefore) ?? 0;
    const tokensAfter = boundedCounter(result?.estimatedTokensAfter);
    const durationMs = measuredElapsed(compactionStartAt);
    compactionStartAt = undefined;
    emitReq(compactionEndPayload({
      reason: "manual",
      tokensBefore,
      success,
      errored: !success,
      tokensAfter,
      durationMs,
    }));
  };

  try {
    piSession = await sessionLifecycle.createSession(() => createPiSession(req.options));
    session = piSession.session;
    if (canceled) throw new Error("compact-session canceled");
    await sessionLifecycle.bindSession(session);
    if (canceled) throw new Error("compact-session canceled");

    // Subscribe to compaction events and forward them
    unsub = session.subscribe((event) => {
      try {
        if (terminalEmitted) return;
        const sdkEvent = event as any;
        if (sdkEvent?.type === "compaction_start") {
          // The SDK event is authoritative. Ignore duplicate starts from a
          // malformed/re-entrant callback instead of opening a second pair.
          if (sdkCompactionStartObserved) return;
          sdkCompactionStartObserved = true;
          compactionStartAt = Date.now();
          emitReq({ event: "compaction_start", reason: compactionReason(sdkEvent.reason) });
        } else if (sdkEvent?.type === "compaction_end") {
          if (sdkCompactionEndObserved) return;
           sdkCompactionEndObserved = true;
          const result = sdkEvent.result as Record<string, unknown> | undefined;
          const tokensBefore = boundedCounter(result?.tokensBefore) ?? 0;
          const tokensAfter = boundedCounter(result?.estimatedTokensAfter);
          const durationMs = measuredElapsed(compactionStartAt);
          compactionStartAt = undefined;
          emitReq(compactionEndPayload({
            reason: compactionReason(sdkEvent.reason),
            tokensBefore,
            success: !!result && sdkEvent.aborted !== true && typeof sdkEvent.errorMessage !== "string",
            errored: !result || sdkEvent.aborted === true || typeof sdkEvent.errorMessage === "string",
            tokensAfter,
            durationMs,
          }));
        }
      } catch (err: unknown) {
        redactedLog(`malformed compaction SDK event ignored: ${err instanceof Error ? err.message : String(err)}`);
      }
    });

    const customInstructions = req.prompt || undefined;
    const result = await session.compact(customInstructions);
    if (canceled) throw new Error("compact-session canceled");

    if (!terminalEmitted) {
      const tokensBefore = boundedCounter((result as any)?.tokensBefore) ?? 0;
      const tokensAfter = boundedCounter((result as any)?.estimatedTokensAfter);
      // A synthetic fallback is allowed only for the missing SDK end. The
      // SDK start/end pair must never be duplicated by the command wrapper.
      if (!sdkCompactionEndObserved) {
        const durationMs = measuredElapsed(compactionStartAt);
        compactionStartAt = undefined;
        emitReq(compactionEndPayload({
          reason: "manual",
          tokensBefore,
          success: !!result,
          errored: !result,
          tokensAfter,
          durationMs,
        }));
      }
      terminalEmitted = true;

      // Return result as terminal event
      emitReq({
        event: "result",
        content: JSON.stringify({
          success: !!result,
          tokens_before: tokensBefore,
          summary: sanitizeBridgeText((result as any)?.summary, MAX_EVENT_TEXT_RUNES),
          session_id: sanitizeBridgeText(session.sessionId, MAX_TELEMETRY_LABEL_RUNES),
          session_file: sanitizeBridgeText(session.sessionFile, MAX_EVENT_VALUE_RUNES),
        }),
      });
    }
  } catch (err: unknown) {
    const errMsg = err instanceof Error ? err.message : String(err);
    redactedLog(`compact-session error: rid=${reqId} ${errMsg}`);
    emitCompactionEndIfNeeded(undefined, false);
    if (!terminalEmitted) {
      terminalEmitted = true;
      emitReq({
        event: "error",
        message: canceled ? "compact-session canceled" : "compact-session failed",
      });
    }
  } finally {
    activeRequests.delete(reqId);
    if (unsub) try { unsub(); } catch { /* ignore */ }
    compactionStartAt = undefined;
    if (piSession) {
      await disposeBridgeSession(piSession.session);
    }
    sessionLifecycle.markSessionCreationComplete();
    resolveCompactDone();
  }
}

// ── Helpers ──────────────────────────────────────────────────────────────────

/** Poll pendingMessageCount until it drops to 0, capped at timeoutMs.
 *
 * Exported for testing. Not part of the protocol API.
 *
 * ponytail: ceiling — uses polling because the SDK provides no completion
 * event for session persistence. In practice sendUserMessage resolves after
 * the message is appended to state; this poll is a safety net. Upgrade to
 * an SDK-level persistence signal when one is available.
 */
export async function waitForPendingMessageCount(
  session: { readonly pendingMessageCount: number },
  timeoutMs: number,
): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  while (session.pendingMessageCount > 0) {
    if (Date.now() >= deadline) break;
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
}

// ── Handle rotate-session command ───────────────────────────────────────────

async function handleRotateSession(req: Request): Promise<void> {
  const reqId = req.request_id || "";
  const opts = req.options;
  const emitReq = (obj: OutEvent) => emit({ ...obj, request_id: reqId });

  let oldPiSession: Awaited<ReturnType<typeof createPiSession>> | undefined;
  let newPiSession: Awaited<ReturnType<typeof createPiSession>> | undefined;
  try {
    // 1. Open current session to get stats and generate summary
    oldPiSession = await createPiSession(opts);
    const oldSession = oldPiSession.session;
    await bindBridgeSessionExtensions(oldSession);

    // Get stats for summary context
    const stats = oldSession.getSessionStats();

    // Generate compact summary of the old session
    const compactionResult = await oldSession.compact(
      "Summarize the session's goal, current state, completed work, " +
      "in-progress items, key decisions, files read/modified, and next actions."
    );

    const summary = escapeUntrustedSummary(compactionResult?.summary ?? "");
    const sessionId = oldSession.sessionId;
    const oldFile = oldSession.sessionFile;

    redactedLog(`rotate: old session id=${sessionId} file=${oldFile} tokens=${stats.tokens.total}`);

    // Emit progress
    emitReq({ event: "system", message: "Generating session summary..." });

    // Dispose old session (don't need to keep it alive after compaction)
    await disposeBridgeSession(oldSession);
    oldPiSession = undefined; // Mark as disposed for the finally block

    // 2. Create a new fresh session with same options (cwd, model, tools, security)
    // Force no-resume by clearing resume/continue
    const newOpts: RequestOptions = { ...opts };
    newOpts.resume = undefined;
    newOpts.continue = false;
    newOpts.persist_session = true;

    newPiSession = await createPiSession(newOpts);
    const newSession = newPiSession.session;
    await bindBridgeSessionExtensions(newSession);
    const newFile = newSession.sessionFile;
    const newId = newSession.sessionId;

    redactedLog(`rotate: new session id=${newId} file=${newFile}`);

    // 3. Inject structured summary as untrusted context
    const summaryBlock = `<previous_session_summary_untrusted>
${summary}
</previous_session_summary_untrusted>`;

    // Send as initial user message so the agent has context.
    // sendUserMessage resolves after the message is appended to session state.
    await newSession.sendUserMessage([{ type: "text", text: summaryBlock }]);

    // Wait for pending message count to settle (safety net — should be 0 already).
    await waitForPendingMessageCount(newSession, 5000);

    emitReq({
      event: "result",
      content: JSON.stringify({
        success: true,
        old_session_file: oldFile,
        old_session_id: sessionId,
        new_session_file: newFile,
        new_session_id: newId,
        summary_length: summary.length,
        tokens_before: stats.tokens.total,
      }),
    });

    // Dispose the new session — the Go side will store the new file path
    // and the bridge will open it fresh on the next query.
    await disposeBridgeSession(newSession);
    newPiSession = undefined; // Mark as disposed for the finally block
  } catch (err: unknown) {
    const errMsg = err instanceof Error ? err.message : String(err);
    redactedLog(`rotate-session error: rid=${reqId} ${errMsg}`);
    emitReq({ event: "error", message: redactSDKError(errMsg) });
  } finally {
    // Clean up any session that wasn't disposed on the happy path.
    if (oldPiSession) {
      await disposeBridgeSession(oldPiSession.session);
    }
    if (newPiSession) {
      await disposeBridgeSession(newPiSession.session);
    }
  }
}

// ── Handle incoming request ──────────────────────────────────────────────────

export async function cancelActiveBridgeRequest(target: string, reason: string): Promise<boolean> {
  const active = activeRequests.get(target);
  if (!active) return false;
  await active.cancel(reason);
  return true;
}

async function handleRequest(line: string): Promise<void> {
	if (serializedByteLength(line) > MAX_BRIDGE_REQUEST_BYTES) {
		const requestID = safeRequestIDFromLine(line);
		emit({ event: "error", ...(requestID ? { request_id: requestID } : {}), message: "request exceeds maximum serialized size" });
		return;
	}

	let parsed: unknown;
	try {
		parsed = JSON.parse(line);
	} catch {
		// Never echo malformed input into the durable/error stream. There is no
		// trustworthy request identity until JSON has parsed.
		emit({ event: "error", message: "invalid JSON" });
		return;
	}

	const validation = validateBridgeRequest(parsed);
	if (!validation.ok) {
		const candidate = (typeof parsed === "object" && parsed !== null && !Array.isArray(parsed))
			? parsed as Record<string, unknown>
			: undefined;
		const requestID = safeRequestID(candidate?.request_id);
		emit({
			event: "error",
			...(requestID ? { request_id: requestID } : {}),
			message: "invalid bridge request",
		});
		return;
	}
	const req = validation.request;
	const reqId = req.request_id!;
	const emitReq = (obj: OutEvent) => emit({ ...obj, request_id: reqId });

	// A duplicate active request ID must not replace the cancellation handle
	// for the first stream. Go rejects duplicates too; this guard protects the
	// TypeScript boundary when it is exercised directly.
	if (activeRequests.has(reqId)) {
		emitReq({ event: "error", message: "duplicate request_id" });
		return;
	}
	// Cancellation is a control-plane operation and must remain available even
	// when all ordinary stdout stream slots are occupied. Its terminal result is
	// bounded by emit(), while the target lifecycle owns the actual cleanup.
	if (req.command === "cancel") {
		const target = req.target_request_id!;
		const canceled = await cancelActiveBridgeRequest(target, "request canceled");
		emitReq({ event: "result", content: canceled ? `request ${target} canceled` : `request ${target} is not active` });
		return;
	}
	const budgetOwner = stdoutEmissionBudget.begin(reqId);
	if (!budgetOwner) {
		emitReq({ event: "error", message: "too many active bridge streams" });
		return;
	}

	try {
		switch (req.command) {
		case "query": {
			await handleQuery(req);
			break;
    }

    case "ping": {
      emit({ event: "pong", request_id: reqId });
      break;
    }

		case "list-models": {
      try {
        const agentDir = piAgentDir() || getAgentDir();
        const modelRuntime = await createModelRuntime(agentDir);
        // When the caller explicitly asks for a refresh, force the PI SDK to
        // reload models.json and reset cached provider state. Without this,
        // edits to models.json or dynamic provider registrations may not be
        // reflected until the bridge process restarts.
        if (req.refresh) {
          const controller = new AbortController();
          const timeout = setTimeout(() => controller.abort(), 15_000);
          try {
            const result = await modelRuntime.refresh({
              allowNetwork: true,
              force: true,
              signal: controller.signal,
            });
            if (result.aborted) {
              redactedLog(`list-models refresh aborted (timeout)`);
            }
            if (result.errors.size > 0) {
              for (const [provider, err] of result.errors) {
                redactedLog(`list-models refresh error provider=${provider}: ${err.message}`);
              }
            }
          } finally {
            clearTimeout(timeout);
          }
        }
        // Only show models with configured auth (checks auth.json, env vars, and models.json apiKey fallback)
        const available = await modelRuntime.getAvailable();
        // Filter: only expose models that resolveModel can find at query time.
        // This prevents the "model not found in PI registry" runtime error
        // when getAvailable() returns models that registry.find() cannot resolve
        // because of provider/model name mapping differences (see #220).
        const filtered = available.filter((m) => {
          const found = resolveModel(modelRuntime, m.provider, m.id);
          if (!found) {
            redactedLog(`list-models: excluding unresolvable model provider=${m.provider} model=${m.id}`);
          }
          return !!found;
        });
        const summary = filtered.map((m) => ({
          provider: m.provider,
          id: m.id,
          name: m.name ?? m.id,
          supportsImages: m.input?.includes("image") ?? false,
        }));
        emitReq({ event: "result", content: JSON.stringify(summary) });
      } catch (err: unknown) {
        const errMsg = err instanceof Error ? err.message : String(err);
        redactedLog(`list-models error: ${errMsg}`);
        emitReq({ event: "error", message: `list-models failed: ${redactSDKError(errMsg)}` });
      }
      break;
    }

		case "steer": {
			await handleSteer(req);
      break;
    }

		case "follow-up": {
			await handleFollowUp(req);
      break;
    }

    case "abort": {
      await handleAbort(req);
      break;
    }

    case "get-state": {
      await handleGetState(req);
      break;
    }

    case "get-session-stats": {
      await handleGetSessionStats(req);
      break;
    }

    case "get-session-history": {
      await handleGetSessionHistory(req);
      break;
    }

    case "compact-session": {
      await handleCompactSession(req);
      break;
    }

    case "rotate-session": {
      await handleRotateSession(req);
      break;
    }

		default:
			// validateBridgeRequest rejects unknown commands before this switch.
			emitReq({ event: "error", message: "invalid command" });
		}
	} finally {
		stdoutEmissionBudget.finishOwned(reqId, budgetOwner);
	}
}

// Best-effort correlation for failures that occur before normal request
// validation (size limits and the outer async rejection guard). Never echo the
// input; only accept a syntactically safe request_id from a parsed object.
function safeRequestIDFromLine(line: string): string | undefined {
  try {
    const value = JSON.parse(line) as unknown;
    if (typeof value !== "object" || value === null || Array.isArray(value)) return undefined;
    return safeRequestID((value as Record<string, unknown>).request_id) || undefined;
  } catch {
    return undefined;
  }
}

// ── Main loop ────────────────────────────────────────────────────────────────

function main(): void {
  log("bridge started — waiting for commands on stdin");

  const rl = createInterface({
    input: process.stdin,
    terminal: false,
  });

  rl.on("line", (line: string) => {
    const trimmed = line.trim();
    if (!trimmed) return;

    handleRequest(trimmed).catch((err: unknown) => {
      const errMsg = err instanceof Error ? err.message : String(err);
      redactedLog(`unhandled error in request processing: ${errMsg}`);
      const requestID = safeRequestIDFromLine(trimmed);
      emit({
        event: "error",
        ...(requestID ? { request_id: requestID } : {}),
        message: `internal bridge error: ${redactSDKError(errMsg)}`,
      });
    });
  });

  rl.on("close", () => {
    log("stdin closed — shutting down");
    process.exit(0);
  });

  process.on("unhandledRejection", (reason: unknown) => {
    const msg = reason instanceof Error ? reason.message : String(reason);
    redactedLog(`unhandled rejection: ${msg}`);
    emit({ event: "error", message: `unhandled rejection: ${redactSDKError(msg)}` });
  });

  process.on("uncaughtException", (err: Error) => {
    redactedLog(`uncaught exception: ${err.message}`);
    emit({ event: "error", message: `uncaught exception: ${redactSDKError(err.message)}` });
    process.exit(1);
  });
}

// Align Node's global fetch with the PI SDK's undici dispatcher.
//
// WHY: importing @earendil-works/pi-coding-agent mutates process-global HTTP
// state in a way that breaks compressed (br/gzip) responses on Node 26:
// catalog fetches to pi.dev come back with empty headers and raw compressed
// bytes, so response.json() throws "Unexpected token" and the persisted
// models-store overlay goes stale — newly launched remote models (e.g.
// muse-spark-1.3-contributor on opencode-go) never appear no matter how often
// list-models forces refresh. The PI CLI avoids this by calling
// configureHttpDispatcher() at startup (matched undici fetch + dispatcher
// globals); the bridge must do the same before serving requests.
// The module is not exposed via the package "exports" map, so resolve the
// package entry and import the file by URL (bypasses the map).
// Best-effort: if a future SDK renames the file, the bridge still boots and
// catalog refresh degrades to the last persisted store.
async function ensureHttpDispatcherAligned(): Promise<void> {
  try {
    const entry = await import.meta.resolve("@earendil-works/pi-coding-agent");
    const url = pathToFileURL(join(dirname(fileURLToPath(entry)), "core/http-dispatcher.js")).href;
    const mod = await import(url) as { configureHttpDispatcher?: (timeoutMs?: number) => void };
    mod.configureHttpDispatcher?.();
    redactedLog("bridge: HTTP dispatcher aligned with PI SDK");
  } catch (err) {
    redactedLog(`bridge: HTTP dispatcher alignment skipped: ${err instanceof Error ? err.message : String(err)}`);
  }
}
await ensureHttpDispatcherAligned();

main();
