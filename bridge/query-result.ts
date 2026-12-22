// Query result responsibility: prompt/image dispatch, PI SDK error
// detection, terminal result/error emission, per-execution metrics and the
// idle timer hand-off (task 2.1 of openspec/changes/bridge-responsibility-split).
//
// Extraction from handleQuery in index.ts with behaviour preserved verbatim:
// the prompt dispatch order (text+images / text-only fallback / plain prompt),
// the post-turn PI error classification, the single terminal result event and
// the owner-gated idle timer are the same code, in the same order, with the
// same guards. Shared mutable query state (terminalEmitted, canceled) is read
// through getters; every index.ts-owned primitive arrives as an injected
// callback, so this module has NO runtime imports from index.ts (types only)
// and owns no registries.
import type { ImageContent, TextContent } from "@earendil-works/pi-ai";
import type {
  ChatSessionState,
  ExecutionMetrics,
  PiAgentSession,
  SessionUsageSnapshot,
} from "./index";

// ── Types ────────────────────────────────────────────────────────────────────

/** Narrow view of the Go-side image attachment consumed by the prompt step.
 * Mirrors index.ts ImageAttachment (not exported); structurally identical, so
 * RequestOptions.images assigns to it without a cast. */
export interface QueryPromptImage {
  path?: string;
  data?: string;
  media_type?: string;
}

/** Terminal NDJSON events this module may emit. Type aliases (not
 * interfaces) so they carry an implicit index signature and stay assignable
 * to index.ts OutEvent ({ event: string; request_id?: string; [k]: unknown }). */
export type QueryErrorTerminalEvent = {
  event: "error";
  message: string;
};

export type QueryResultTerminalEvent = {
  event: "result";
  content: string;
  cost_usd: number;
  session_id: string;
  session_file: string | undefined;
  duration_ms: number;
  num_turns: number;
  input_tokens: number;
  output_tokens: number;
  execution_metrics?: ExecutionMetrics;
};

export type QueryTerminalEvent = QueryErrorTerminalEvent | QueryResultTerminalEvent;

/** Evidence handed to the injected completion classifier (the shape of
 * QueryCancellationLifecycle.classifyCompletion in index.ts). */
export interface QueryCompletionEvidence {
  piError?: string;
  stopReason?: string;
  lastErrorMsg?: string;
  zeroTokens: boolean;
  turnCount: number;
  assistantMessages: number;
}

export interface QueryCompletionDecision {
  intentionalAbort: boolean;
  errorMessage?: string;
}

/** Minimal stats shape snapshotSessionUsage accepts in index.ts. */
export interface QuerySessionStatsLike {
  tokens?: { input?: unknown; output?: unknown } | null;
  assistantMessages?: unknown;
}

/** Narrow context supplied by the query orchestrator (query.ts / index.ts).
 * State owned elsewhere (terminalEmitted, canceled, turnCount, usageBefore)
 * is passed in through getters/parameters — never duplicated here. */
export interface QueryResultContext {
  readonly reqId: string;
  readonly chatKey: string;
  readonly prompt: string;
  readonly images: QueryPromptImage[] | undefined;
  readonly sessionOwner: symbol;
  readonly log: (message: string) => void;
  readonly redact: (message: string) => string;
  readonly isTerminalEmitted: () => boolean;
  readonly isRequestCanceled: () => boolean;
  readonly emitTerminalOnce: (event: QueryTerminalEvent) => boolean;
  readonly classifyCompletion: (evidence: QueryCompletionEvidence) => QueryCompletionDecision;
  readonly snapshotUsage: (stats: QuerySessionStatsLike | null | undefined) => SessionUsageSnapshot | undefined;
  readonly computeExecutionMetrics: (
    before: SessionUsageSnapshot | undefined,
    after: SessionUsageSnapshot | undefined,
    turnCount: number,
  ) => ExecutionMetrics | undefined;
  readonly lookupChatSession: () => ChatSessionState | undefined;
  readonly startIdleTimer: (sessionState: ChatSessionState, chatKey: string) => void;
}

// ── Image attachments ─────────────────────────────────────────────────
// Converts Go-side image attachments to PI SDK image blocks, skipping
// entries without inline data. Shared by query, steer and follow-up so a
// concurrent image message (steer/follow-up) carries the same bytes as an
// idle one instead of degrading to text-only.
// Moved from index.ts verbatim; redactedLog arrives as the injected log.
export function buildImageContents(
  images: QueryPromptImage[] | undefined,
  reqId: string,
  context: string,
  log: (message: string) => void,
): ImageContent[] {
  const blocks: ImageContent[] = [];
  if (!images) {
    return blocks;
  }
  for (const img of images) {
    if (!img.data || !img.media_type) {
      log(`${context} image skipped: missing inline data or media type rid=${reqId}`);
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

// ── Prompt dispatch ──────────────────────────────────────────────────────────

/** Sends the user prompt to the PI session, preserving handleQuery's exact
 * branch order: text+images when at least one attachment survived conversion,
 * text-only when every attachment was skipped (so the turn still progresses
 * instead of stalling), plain prompt otherwise. The original empty try/finally
 * wrapper was a no-op (its comment documents where cleanup lives: the
 * subscription stays alive for steer/followUp/abort; cancellation disposes via
 * cancelActive or the canceled guards), so it is not reproduced here. */
export async function sendQueryPrompt(ctx: QueryResultContext, session: PiAgentSession): Promise<void> {
  const images = ctx.images;
  const imageBlocks = buildImageContents(images, ctx.reqId, "query", ctx.log);
  if (images && images.length > 0 && imageBlocks.length > 0) {
    const contentBlocks: Array<TextContent | ImageContent> = [{ type: "text", text: ctx.prompt }];
    contentBlocks.push(...imageBlocks);
    await session.sendUserMessage(contentBlocks);
  } else if (images && images.length > 0) {
    // All attachments were skipped (logged above) — send text only so
    // the turn still progresses instead of stalling.
    await session.sendUserMessage([{ type: "text", text: ctx.prompt }]);
  } else {
    await session.prompt(ctx.prompt, { source: "rpc" });
  }
}

// ── Metrics baseline ─────────────────────────────────────────────────────────

/** Baseline for per-execution metrics: capture right before the user
 * prompt so cumulative session counters from resumed runs are excluded.
 * A failed snapshot stays unknown rather than aborting the query.
 * Returns the snapshot the orchestrator later passes to
 * emitQueryResultTerminal (mirroring handleQuery's `let usageBefore`). */
export function captureQueryUsageBaseline(
  ctx: QueryResultContext,
  session: PiAgentSession,
): SessionUsageSnapshot | undefined {
  try {
    return ctx.snapshotUsage(session.getSessionStats());
  } catch {
    return undefined;
  }
}

// ── PI SDK error detection ───────────────────────────────────────────────────

/** Check for PI SDK error state after prompt completes.
 * The SDK clears state.errorMessage at run start, so we also check:
 * 1. state.errorMessage (set during current run failures)
 * 2. Last message stopReason (set on API errors)
 * 3. Heuristic: 0 tokens with work claimed = silent failure
 * Emits the terminal error through the once-only terminal callback; an
 * intentional abort emits the "request canceled" terminal, exactly as before. */
export function detectQueryPiError(ctx: QueryResultContext, session: PiAgentSession, turnCount: number): void {
  if (ctx.isTerminalEmitted() || ctx.isRequestCanceled()) return;

  const stats = session.getSessionStats();
  const piError = session.state.errorMessage;
  const lastMessages = session.state.messages ?? [];
  let stopReason: string | undefined;
  let lastErrorMsg: string | undefined;
  if (lastMessages.length > 0) {
    const lastMsg = lastMessages[lastMessages.length - 1];
    if (lastMsg.role === "assistant") {
      // Pre-existing pattern from handleQuery: stopReason/errorMessage are
      // not part of the SDK message union and were read through a cast.
      stopReason = (lastMsg as any).stopReason;
      lastErrorMsg = (lastMsg as any).errorMessage;
    }
  }
  const decision = ctx.classifyCompletion({
    piError,
    stopReason,
    lastErrorMsg,
    zeroTokens: stats.tokens.input === 0 && stats.tokens.output === 0 && stats.cost === 0,
    turnCount,
    assistantMessages: stats.assistantMessages,
  });
  if (decision.errorMessage) {
    ctx.log(`query PI SDK error: rid=${ctx.reqId} stopReason=${stopReason ?? "unknown"} ${decision.errorMessage}`);
    ctx.emitTerminalOnce({ event: "error", message: ctx.redact(decision.errorMessage) });
  } else if (decision.intentionalAbort) {
    ctx.emitTerminalOnce({ event: "error", message: ctx.redact("request canceled") });
  }
}

// ── Terminal result + idle timer ─────────────────────────────────────────────

/** Emits the single terminal result event with per-execution metrics and
 * starts the idle timer when this request still owns the chat session.
 * Mirrors handleQuery verbatim: guarded by terminalEmitted/canceled, metrics
 * delta from the pre-prompt baseline, and the idle timer started only while
 * the published session still carries this request's owner symbol. */
export function emitQueryResultTerminal(
  ctx: QueryResultContext,
  session: PiAgentSession,
  params: {
    sessionId: string;
    startedAt: number;
    turnCount: number;
    usageBefore: SessionUsageSnapshot | undefined;
  },
): void {
  if (ctx.isTerminalEmitted() || ctx.isRequestCanceled()) return;

  const stats = session.getSessionStats();
  const content = session.getLastAssistantText() ?? "";
  const executionMetrics = ctx.computeExecutionMetrics(params.usageBefore, ctx.snapshotUsage(stats), params.turnCount);
  ctx.emitTerminalOnce({
    event: "result",
    content,
    cost_usd: stats.cost,
    session_id: params.sessionId,
    session_file: session.sessionFile,
    duration_ms: Date.now() - params.startedAt,
    num_turns: params.turnCount || stats.assistantMessages,
    input_tokens: stats.tokens.input,
    output_tokens: stats.tokens.output,
    ...(executionMetrics ? { execution_metrics: executionMetrics } : {}),
  });

  // Start idle timer — session stays alive for subsequent steer/followUp/abort
  const currentCs = ctx.lookupChatSession();
  if (currentCs?.owner === ctx.sessionOwner) {
    ctx.startIdleTimer(currentCs, ctx.chatKey);
  }
}