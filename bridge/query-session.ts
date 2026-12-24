// Query session responsibility: chat-key ownership protocol, serialized PI
// session creation/binding, extension-tool settling, security-hook install,
// chat-session publication and failure cleanup (task 2.2 of
// openspec/changes/bridge-responsibility-split).
//
// Extraction from handleQuery in index.ts with behaviour preserved verbatim:
// claim → gate → create → gate → bind → gate → remember → tool wait → gate →
// system event, then hook install → publish → post-publish re-check, plus the
// catch-block failure cleanup and the finally-block ownership release. The
// shared registries (chatSessions, chatSessionOwners, activeRequests) stay in
// their single owner in index.ts — every registry operation arrives as an
// injected callback. This module has NO runtime imports from index.ts (types
// only) and duplicates no registry.
//
// Concurrency invariants (gotchas/bridge-concurrent-session-creation,
// gotchas/pi-temporary-session-disposal):
// - PI session creation is only ever triggered through the injected
//   createPiSession callback, which index.ts wires to the serialized wrapper
//   (createPiSession → serializePiSessionCreation). Never wire
//   createPiSessionInner: concurrent extension loading crashes the bridge.
// - A created session is disposed exactly (disposeBridgeSession on the tracked
//   session), never by key-only cleanup that could hit a replacement session.
// - Cancellation during creation/binding is owned by the request lifecycle
//   (BridgeSessionRequestLifecycle) passed in through the context.
import type { ChatSessionState, PiAgentSession, RegisteredToolSession, SecurityContext } from "./index";
import type { QueryPromptImage } from "./query-result";

// ── Types ────────────────────────────────────────────────────────────────────

/** Narrow view of index.ts RequestOptions (not exported): only the fields the
 * query session protocol reads. The same object reference is forwarded to the
 * injected createPiSession callback, so no option is lost at runtime. */
export interface QueryChatOptions {
  cwd?: string;
  allowed_tools?: string[];
  disallowed_tools?: string[];
  cron_cli_path?: string;
  soft_rules_enforced?: boolean;
  images?: QueryPromptImage[];
  security?: SecurityContext;
}

/** Narrow slice of index.ts BridgeSessionRequestLifecycle used here: session
 * creation tracking and extension binding. The full lifecycle (cancel,
 * trackSession, markSessionCreationComplete) stays with the orchestrator. */
export interface QuerySessionBinding {
  createSession<T extends { session: PiAgentSession }>(factory: () => Promise<T>): Promise<T>;
  bindSession(session: PiAgentSession): Promise<void>;
}

/** System event announcing the bound session. Type alias (not interface) so
 * it carries an implicit index signature and stays assignable to index.ts
 * OutEvent ({ event: string; request_id?: string; [k]: unknown }). */
export type QuerySystemEvent = {
  event: "system";
  session_id: string;
  session_file: string | undefined;
  tools: string[];
  model: string;
};

/** Narrow context supplied by the query orchestrator (query.ts / index.ts).
 * Mutable query state (canceled flag, registries) is reached through getters
 * and callbacks owned by index.ts; only trackedSession is mutated here, right
 * after session creation, mirroring handleQuery's `session` local. */
export interface QuerySessionContext {
  readonly reqId: string;
  readonly chatKey: string;
  readonly options: QueryChatOptions | undefined;
  readonly sessionOwner: symbol;
  readonly binding: QuerySessionBinding;
  readonly log: (message: string) => void;
  readonly isRequestCanceled: () => boolean;
  readonly ownsChat: () => boolean;
  readonly createPiSession: (options: QueryChatOptions | undefined) => Promise<{ session: PiAgentSession }>;
  readonly disposeSession: (session: PiAgentSession) => Promise<void>;
  readonly cleanupChat: (expectedOwner?: symbol) => Promise<void>;
  readonly lookupChatSession: () => ChatSessionState | undefined;
  readonly hasChatSession: () => boolean;
  readonly deleteChatOwner: () => void;
  readonly registerChatSession: (state: ChatSessionState) => boolean;
  readonly rememberSessionInfo: (sessionId: string, sessionFile: string | undefined) => void;
  readonly translateTools: (
    allowed: string[] | undefined,
    disallowed: string[] | undefined,
  ) => string[] | undefined;
  readonly waitForTools: (session: RegisteredToolSession, expected: readonly string[]) => Promise<string[]>;
  readonly installSecurityHook: (
    session: PiAgentSession,
    security: SecurityContext,
    cronCLIPath?: string,
    softRules?: boolean,
  ) => () => void;
  readonly emitReq: (event: QuerySystemEvent) => void;
  /** Mirrors handleQuery's `session` local: set right after creation so
   * cleanupQuerySessionFailure can reach the exact session even when a later
   * setup step throws or the request is canceled mid-creation. */
  trackedSession?: PiAgentSession;
}

/** Inputs for createQuerySessionContext: the full context minus the claimed
 * owner (claimed at creation) and the mutable tracked-session slot. */
export type QuerySessionContextInputs = Omit<QuerySessionContext, "sessionOwner" | "trackedSession"> & {
  /** index.ts claimChatSessionOwner: registers a fresh owner symbol for the
   * chat key and returns it. Claiming happens exactly once, at context
   * creation — preserving handleQuery's claim-first order. */
  claimChatOwner: (chatKey: string) => symbol;
};

export interface PreparedQuerySession {
  session: PiAgentSession;
  sessionId: string;
}

// Extension tools register asynchronously after bindExtensions. Wait for
// the allowed subset before the first turn; without this, the model can be
// started with a partial registry (observed with web_search/fetch_content
// and the ai-memory tools).
const EXPECTED_EXTENSION_TOOLS = ["web_search", "fetch_content", "memory_query", "memory_write_page"];

// ── Ownership protocol ───────────────────────────────────────────────────────

/** Creates the per-request context and claims chat ownership, exactly as
 * handleQuery does at its first step. */
export function createQuerySessionContext(inputs: QuerySessionContextInputs): QuerySessionContext {
  const { claimChatOwner, ...rest } = inputs;
  return { ...rest, sessionOwner: claimChatOwner(rest.chatKey) };
}

/** Ownership gate: mirrors handleQuery's `canceled || !ownsChatSession(...)`
 * checks — cancellation is consulted first, exactly as before. When a session
 * already exists it is disposed directly: key-only cleanup could remove a
 * replacement session owned by a newer request. Throws the same
 * Error("request canceled") the original gates threw. */
async function ensureQuerySessionOwned(ctx: QuerySessionContext, session?: PiAgentSession): Promise<void> {
  if (!ctx.isRequestCanceled() && ctx.ownsChat()) return;
  if (session) await ctx.disposeSession(session);
  throw new Error("request canceled");
}

/** handleQuery's finally-block ownership release. The session itself is NOT
 * disposed here — it stays in chatSessions for steer/followUp/abort. */
export function releaseQueryChatOwnership(ctx: QuerySessionContext): void {
  if (!ctx.hasChatSession() && ctx.ownsChat()) {
    ctx.deleteChatOwner();
  }
}

// ── Session acquisition ──────────────────────────────────────────────────────

async function waitForQueryExtensionTools(
  ctx: QuerySessionContext,
  session: PiAgentSession,
  effectiveToolNames: string[],
): Promise<void> {
  const expectedExtensionTools = EXPECTED_EXTENSION_TOOLS.filter((name) => effectiveToolNames.includes(name));
  // Cast preserved from handleQuery: the PI session exposes getAllTools()
  // through a surface the RegisteredToolSession boundary describes.
  const piActive = await ctx.waitForTools(session as unknown as RegisteredToolSession, expectedExtensionTools);
  await ensureQuerySessionOwned(ctx, session);
  const missingExtensionTools = expectedExtensionTools.filter(
    (name) => !piActive.includes(name),
  );
  if (missingExtensionTools.length > 0) {
    ctx.log(
      `extension tools missing after wait — rid=${ctx.reqId} missing=[${missingExtensionTools.join(",")}] registered=[${piActive.join(",")}]`,
    );
  }
  const hasMcpProxy = effectiveToolNames.includes("mcp");
  const hasWebSearch = effectiveToolNames.includes("web_search");
  const profile = ctx.options?.security?.profile ?? "none";
  ctx.log(
    `session tools — rid=${ctx.reqId} profile=${profile} ` +
    `active=[${effectiveToolNames.join(",")}] ` +
    `pi_active=[${piActive.join(",")}] ` +
    `mcp_proxy=${hasMcpProxy ? "on" : "off"} web_search=${hasWebSearch ? "on" : "off"}`,
  );
}

function emitQuerySessionSystemEvent(
  ctx: QuerySessionContext,
  session: PiAgentSession,
  sessionId: string,
  effectiveToolNames: string[],
): void {
  ctx.emitReq({
    event: "system",
    session_id: sessionId,
    session_file: session.sessionFile,
    tools: effectiveToolNames,
    model: session.model ? `${session.model.provider}/${session.model.id}` : "",
  });
}

/** Runs handleQuery's full session-acquisition sequence, in order: cleanup of
 * any previous chat session, ownership gate, tool allowlist translation,
 * serialized PI session creation, extension binding (each followed by its
 * ownership gate), session remember, extension-tool settling and the system
 * event. Throws Error("request canceled") at any gate; the created session is
 * tracked on ctx.trackedSession for cleanupQuerySessionFailure. */
export async function prepareQuerySession(ctx: QuerySessionContext): Promise<PreparedQuerySession> {
  // Clean up any existing session for this chat
  await ctx.cleanupChat();
  await ensureQuerySessionOwned(ctx);

  // Compute effective tools before session creation so we can report
  // the full list (including extension tools like mcp, code_search, etc.)
  // even if the PI SDK's getActiveToolNames() returns a stale/incomplete
  // set (see lessons/pi-sdk-extension-tools-must-survive-allowlist.md).
  const effectiveToolNames =
    ctx.translateTools(ctx.options?.allowed_tools, ctx.options?.disallowed_tools) ?? [];

  const created = await ctx.binding.createSession(() => ctx.createPiSession(ctx.options));
  const session = created.session;
  ctx.trackedSession = session;
  await ensureQuerySessionOwned(ctx, session);

  await ctx.binding.bindSession(session);
  // This request became stale while extension binding was pending. It
  // never owned chatSessions, so dispose this exact session directly;
  // key-only cleanup could remove the replacement session.
  await ensureQuerySessionOwned(ctx, session);

  ctx.rememberSessionInfo(session.sessionId, session.sessionFile);
  await waitForQueryExtensionTools(ctx, session, effectiveToolNames);
  emitQuerySessionSystemEvent(ctx, session, session.sessionId, effectiveToolNames);

  return { session, sessionId: session.sessionId };
}

// ── Publication ──────────────────────────────────────────────────────────────

/** Installs the security hook (when enabled), publishes the ChatSessionState
 * under ownership and re-checks cancellation after storing — handleQuery's
 * exact publication sequence. Returns the published state; throws
 * Error("request canceled") when registration loses the ownership race or the
 * request went stale while setup was running. */
export async function publishQuerySession(
  ctx: QuerySessionContext,
  prepared: PreparedQuerySession,
  unsubPersistent: () => void,
): Promise<ChatSessionState> {
  // Register security tool_call hook if enabled.
  // Uses session.agent.beforeToolCall (PI SDK hook that can block tools) rather than
  // the non-existent session.on("tool_call") — the Agent class exposes beforeToolCall
  // as a direct property, and AgentSession._installAgentToolHooks() already sets it for
  // the extension runner. We wrap the existing hook to chain security before extensions.
  let unsubHook: (() => void) | undefined;
  if (ctx.options?.security?.enabled) {
    unsubHook = ctx.installSecurityHook(prepared.session, ctx.options.security, ctx.options.cron_cli_path, ctx.options.soft_rules_enforced);
  }

  // Store the chat session
  const chatSession: ChatSessionState = {
    session: prepared.session,
    owner: ctx.sessionOwner,
    sessionId: prepared.sessionId,
    sessionFile: prepared.session.sessionFile,
    currentReqId: ctx.reqId,
    cwd: ctx.options?.cwd || process.cwd(),
    unsubPersistent,
    unsubHook,
    createdAt: Date.now(),
  };
  if (!ctx.registerChatSession(chatSession)) {
    await ctx.disposeSession(prepared.session);
    throw new Error("request canceled");
  }

  // Re-check cancel after storing — guards race between session setup and cancel
  if (ctx.isRequestCanceled() || !ctx.ownsChat()) {
    const current = ctx.lookupChatSession();
    if (current?.session === prepared.session && current.owner === ctx.sessionOwner) {
      await ctx.cleanupChat(ctx.sessionOwner);
    } else {
      await ctx.disposeSession(prepared.session);
    }
    throw new Error("request canceled");
  }
  return chatSession;
}

// ── Failure cleanup ──────────────────────────────────────────────────────────

/** handleQuery's catch-block session cleanup: removes the failed session
 * whether setup stopped before storage or failed after it was stored, and
 * never cleans a newer replacement for this request. */
export async function cleanupQuerySessionFailure(
  ctx: QuerySessionContext,
  session: PiAgentSession | undefined,
): Promise<void> {
  if (!session) return;
  const current = ctx.lookupChatSession();
  if (current?.session === session && current.owner === ctx.sessionOwner && ctx.ownsChat()) {
    await ctx.cleanupChat(ctx.sessionOwner);
  } else {
    // The request may have been superseded after it lost ownership. Do
    // not use key-only cleanup here: the key may now address a newer
    // session, or no session may have been registered at all.
    await ctx.disposeSession(session);
  }
}