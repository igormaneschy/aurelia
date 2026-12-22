// Characterization tests for the bridge query entry point (task 1.1 of
// openspec/changes/bridge-responsibility-split).
//
// These tests drive the REAL handleRequest -> handleQuery flow over NDJSON
// with a deterministic fake PI session installed through the internal test
// seam (setPiSessionFactoryForTests). They pass on the pre-extraction tree
// and must fail if event fields, correlation, cancellation, follow-up/steer,
// SDK error handling or metrics change — they are the regression net for the
// upcoming module split, not a test of the fake itself.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import {
  activeRequests,
  chatKey,
  chatSessionOwners,
  chatSessions,
  cleanupChatSession,
  handleRequest,
  setPiSessionFactoryForTests,
} from "./index.ts";
import type { PiAgentSession, PiSessionFactory } from "./index.ts";

interface CapturedEvent {
  event: string;
  request_id?: string;
  [key: string]: unknown;
}

function captureStdout(): { chunks: string[]; restore: () => void } {
  const original = process.stdout.write;
  const chunks: string[] = [];
  process.stdout.write = ((chunk: string | Uint8Array): boolean => {
    chunks.push(String(chunk));
    return true;
  }) as typeof process.stdout.write;
  return {
    chunks,
    restore: () => {
      process.stdout.write = original;
    },
  };
}

function parseStdoutEvents(chunks: string[]): CapturedEvent[] {
  return chunks.join("").split("\n").filter(Boolean).map((line) => JSON.parse(line) as CapturedEvent);
}

function deferred(): { promise: Promise<void>; resolve: () => void } {
  let resolve!: () => void;
  const promise = new Promise<void>((res) => { resolve = res; });
  return { promise, resolve };
}

async function withTimeout<T>(promise: Promise<T>, ms: number, label: string): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const timeout = new Promise<never>((_, reject) => {
    timer = setTimeout(() => reject(new Error(`${label} timed out after ${ms}ms`)), ms);
  });
  try {
    return await Promise.race([promise, timeout]);
  } finally {
    if (timer) clearTimeout(timer);
  }
}

interface FakeSessionStats {
  input: number;
  output: number;
  assistantMessages: number;
  cost: number;
}

interface FakePiSessionOptions {
  sessionId: string;
  baseline?: FakeSessionStats;
  // Gated prompts stay pending until releasePrompt() — used to cancel an
  // in-flight query deterministically.
  gatedPrompt?: boolean;
  // Runs inside prompt() before it resolves (the happy-path event script).
  onPrompt?: (control: FakePiSessionControl) => void | Promise<void>;
  // When set, prompt() rejects with this error instead of running onPrompt.
  promptError?: Error;
}

interface FakePiSessionControl {
  session: PiAgentSession;
  stats: FakeSessionStats;
  prompts: Array<{ text: string; options?: { source?: string } }>;
  followUps: string[];
  steers: string[];
  readonly aborts: number;
  readonly disposes: number;
  readonly binds: number;
  readonly shutdowns: number;
  readonly subscriptions: number;
  readonly unsubscribes: number;
  setSdkError(message: string | undefined): void;
  setLastMessages(messages: Array<Record<string, unknown>>): void;
  setLastAssistantText(text: string): void;
  emitSdkEvent(event: Record<string, unknown>): void;
  releasePrompt(): void;
  promptStarted(): Promise<void>;
}

function createFakePiSession(options: FakePiSessionOptions): FakePiSessionControl {
  const stats: FakeSessionStats = {
    ...(options.baseline ?? { input: 0, output: 0, assistantMessages: 0, cost: 0 }),
  };
  const prompts: Array<{ text: string; options?: { source?: string } }> = [];
  const followUps: string[] = [];
  const steers: string[] = [];
  const tally = { aborts: 0, disposes: 0, binds: 0, shutdowns: 0, subscriptions: 0, unsubscribes: 0 };
  const started = deferred();
  const gate = deferred();
  let sdkError: string | undefined;
  let lastMessages: Array<Record<string, unknown>> = [];
  let lastAssistantText = "";
  let emitToSubscriber: (event: Record<string, unknown>) => void = () => {};

  const session = {
    sessionId: options.sessionId,
    sessionFile: `/${options.sessionId}.jsonl`,
    model: { provider: "fake-provider", id: "fake-model" },
    state: {
      get errorMessage(): string | undefined { return sdkError; },
      get messages(): Array<Record<string, unknown>> { return lastMessages; },
    },
    getAllTools: () => [{ name: "read" }],
    getSessionStats: () => ({
      tokens: { input: stats.input, output: stats.output },
      assistantMessages: stats.assistantMessages,
      cost: stats.cost,
    }),
    getLastAssistantText: () => lastAssistantText,
    subscribe: (callback: (event: unknown) => void) => {
      tally.subscriptions += 1;
      emitToSubscriber = (event) => { callback(event); };
      return () => {
        tally.unsubscribes += 1;
        emitToSubscriber = () => {};
      };
    },
    prompt: async (text: string, promptOptions?: { source?: string }) => {
      prompts.push({ text, options: promptOptions });
      started.resolve();
      if (options.promptError) throw options.promptError;
      if (options.gatedPrompt) {
        await gate.promise;
        return;
      }
      if (options.onPrompt) await options.onPrompt(control);
    },
    followUp: async (prompt: string) => { followUps.push(prompt); return "queued" as const; },
    steer: async (prompt: string) => { steers.push(prompt); },
    abort: async () => { tally.aborts += 1; },
    bindExtensions: async () => { tally.binds += 1; },
    extensionRunner: { emit: async () => { tally.shutdowns += 1; return undefined; } },
    dispose: () => { tally.disposes += 1; },
  };

  const control: FakePiSessionControl = {
    session: session as unknown as PiAgentSession,
    stats,
    prompts,
    followUps,
    steers,
    get aborts() { return tally.aborts; },
    get disposes() { return tally.disposes; },
    get binds() { return tally.binds; },
    get shutdowns() { return tally.shutdowns; },
    get subscriptions() { return tally.subscriptions; },
    get unsubscribes() { return tally.unsubscribes; },
    setSdkError: (message) => { sdkError = message; },
    setLastMessages: (messages) => { lastMessages = messages; },
    setLastAssistantText: (text) => { lastAssistantText = text; },
    emitSdkEvent: (event) => { emitToSubscriber(event); },
    releasePrompt: () => { gate.resolve(); },
    promptStarted: () => started.promise,
  };
  return control;
}

const TEST_USER_ID = 7;

function queryLine(reqId: string, chatId: number, prompt = "pergunta de teste"): string {
  return JSON.stringify({
    command: "query",
    prompt,
    request_id: reqId,
    options: { chat_id: chatId, thread_id: 0, user_id: TEST_USER_ID },
  });
}

function controlLine(command: string, reqId: string, chatId: number, extra: Record<string, unknown> = {}): string {
  return JSON.stringify({
    command,
    request_id: reqId,
    options: { chat_id: chatId, thread_id: 0, user_id: TEST_USER_ID },
    ...extra,
  });
}

async function releaseTestState(key: string, reqIds: string[]): Promise<void> {
  setPiSessionFactoryForTests(undefined);
  await cleanupChatSession(key);
  chatSessions.delete(key);
  chatSessionOwners.delete(key);
  for (const reqId of reqIds) activeRequests.delete(reqId);
}

describe("bridge query entry point (characterization)", () => {
  it("emits the full NDJSON sequence with correlated ids, one terminal and per-request metrics", async () => {
    const key = chatKey(7101, 0, TEST_USER_ID);
    const reqId = "seq-q1";
    const fake = createFakePiSession({
      sessionId: "sess-seq",
      baseline: { input: 100, output: 40, assistantMessages: 1, cost: 0.01 },
      onPrompt: (c) => {
        c.stats.input = 160;
        c.stats.output = 90;
        c.stats.assistantMessages = 2;
        c.stats.cost = 0.02;
        c.setLastAssistantText("resposta final");
        c.emitSdkEvent({ type: "turn_start" });
        c.emitSdkEvent({ type: "message_update", assistantMessageEvent: { type: "text_delta", delta: "Olá" } });
        c.emitSdkEvent({ type: "tool_execution_start", toolName: "bash", toolCallId: "call-1", args: { command: "ls" } });
        c.emitSdkEvent({ type: "tool_execution_end", toolCallId: "call-1", result: { content: [{ type: "text", text: "arquivos" }] } });
        c.emitSdkEvent({ type: "turn_end" });
      },
    });
    setPiSessionFactoryForTests(async () => ({ session: fake.session }));
    const capture = captureStdout();
    try {
      await withTimeout(handleRequest(queryLine(reqId, 7101)), 10_000, "query");
      const events = parseStdoutEvents(capture.chunks);

      // Event sequence: system envelope, scripted SDK events, single result.
      assert.deepEqual(events.map((e) => e.event), [
        "system", "turn_start", "assistant", "tool_use", "tool_result", "turn_end", "result",
      ]);
      // Correlation: every event of the stream carries the query request_id.
      for (const e of events) assert.strictEqual(e.request_id, reqId);

      const system = events[0];
      assert.strictEqual(system.session_id, "sess-seq");
      assert.strictEqual(system.session_file, "/sess-seq.jsonl");
      assert.strictEqual(system.model, "fake-provider/fake-model");
      assert.deepEqual(system.tools, []);

      assert.strictEqual(events[2].text, "Olá");
      assert.strictEqual(events[3].name, "bash");
      assert.deepEqual(events[3].input, { command: "ls" });
      // Tool pairing: start id and result id are the same safe correlation.
      assert.strictEqual(events[4].tool_call_id, events[3].id);
      assert.strictEqual(events[4].tool_call_id, events[3].tool_call_id);
      assert.strictEqual(events[4].content, "arquivos");
      assert.strictEqual(events[4].duration_measured, true);
      assert.ok(typeof events[4].duration_ms === "number" && events[4].duration_ms >= 0);

      // Exactly one terminal event.
      assert.strictEqual(events.filter((e) => e.event === "result" || e.event === "error").length, 1);

      const result = events[6];
      assert.strictEqual(result.content, "resposta final");
      assert.strictEqual(result.session_id, "sess-seq");
      assert.strictEqual(result.num_turns, 1);
      assert.strictEqual(result.input_tokens, 160);
      assert.strictEqual(result.output_tokens, 90);
      assert.strictEqual(result.cost_usd, 0.02);
      assert.ok(typeof result.duration_ms === "number" && result.duration_ms >= 0);
      // Per-request metrics are the delta over the pre-prompt baseline.
      assert.deepStrictEqual(result.execution_metrics, {
        version: 1, input_tokens: 60, output_tokens: 50, turns: 1,
      });

      assert.strictEqual(fake.prompts.length, 1);
      assert.strictEqual(fake.prompts[0].text, "pergunta de teste");
      assert.strictEqual(fake.prompts[0].options?.source, "rpc");

      // Late SDK events after the terminal are suppressed (no extra lines).
      fake.emitSdkEvent({ type: "message_update", assistantMessageEvent: { type: "text_delta", delta: "tardia" } });
      assert.strictEqual(parseStdoutEvents(capture.chunks).length, events.length);
    } finally {
      capture.restore();
      await releaseTestState(key, [reqId]);
    }
  });

  it("keeps the session alive after the terminal and serves real steer/follow-up commands on it", async () => {
    const key = chatKey(7102, 0, TEST_USER_ID);
    const reqId = "persist-q1";
    const fake = createFakePiSession({
      sessionId: "sess-persist",
      // A valid completion (non-zero usage) so the query ends in the result
      // terminal; a zero-token no-op run would classify as an SDK error.
      onPrompt: (c) => {
        c.stats.input = 10;
        c.stats.output = 5;
        c.stats.assistantMessages = 1;
        c.setLastAssistantText("ok");
      },
    });
    setPiSessionFactoryForTests(async () => ({ session: fake.session }));
    const capture = captureStdout();
    try {
      await withTimeout(handleRequest(queryLine(reqId, 7102)), 10_000, "query");

      // The session survives the query terminal for steer/followUp/abort
      // (bridge-side session lifecycle, ADR-0015): same instance, same
      // request, persistent subscription still alive, nothing disposed.
      const cs = chatSessions.get(key);
      assert.ok(cs, "session must stay registered after the query terminal");
      assert.strictEqual(cs.session, fake.session);
      assert.strictEqual(cs.currentReqId, reqId);
      assert.strictEqual(fake.subscriptions, 1);
      assert.strictEqual(fake.unsubscribes, 0);
      assert.strictEqual(fake.binds, 1);
      assert.strictEqual(fake.disposes, 0);

      await withTimeout(handleRequest(controlLine("steer", "persist-steer", 7102, { prompt: "continue aí" })), 10_000, "steer");
      await withTimeout(handleRequest(controlLine("follow-up", "persist-fu", 7102, { prompt: "mais um" })), 10_000, "follow-up");

      assert.deepEqual(fake.steers, ["continue aí"]);
      assert.deepEqual(fake.followUps, ["mais um"]);

      const events = parseStdoutEvents(capture.chunks);
      const queryTerminal = events.find((e) => e.request_id === reqId && (e.event === "result" || e.event === "error"));
      assert.ok(queryTerminal, "query must emit a terminal");
      assert.strictEqual(queryTerminal.event, "result");
      assert.strictEqual(queryTerminal.content, "ok");
      const steerResult = events.find((e) => e.request_id === "persist-steer");
      assert.ok(steerResult, "steer must emit a result event");
      assert.strictEqual(steerResult.event, "result");
      assert.strictEqual(steerResult.content, "steer queued");
      const fuResult = events.find((e) => e.request_id === "persist-fu");
      assert.ok(fuResult, "follow-up must emit a result event");
      assert.strictEqual(fuResult.event, "result");
      assert.strictEqual(fuResult.content, "follow-up queued");
      assert.strictEqual(fuResult.follow_up_status, "queued");
    } finally {
      capture.restore();
      await releaseTestState(key, [reqId, "persist-steer", "persist-fu"]);
    }
  });

  it("cancels an in-flight query with a single error terminal and disposes the session", async () => {
    const key = chatKey(7103, 0, TEST_USER_ID);
    const reqId = "cancel-q1";
    const cancelReqId = "cancel-cmd-1";
    const fake = createFakePiSession({ sessionId: "sess-cancel", gatedPrompt: true });
    setPiSessionFactoryForTests(async () => ({ session: fake.session }));
    const capture = captureStdout();
    try {
      const queryDone = handleRequest(queryLine(reqId, 7103));
      await withTimeout(fake.promptStarted(), 10_000, "prompt start");

      // Real cancel control plane over NDJSON.
      await withTimeout(handleRequest(controlLine("cancel", cancelReqId, 7103, { target_request_id: reqId })), 10_000, "cancel");
      // Let the fake prompt settle so handleQuery can finish.
      fake.releasePrompt();
      await withTimeout(queryDone, 10_000, "query after cancel");

      const events = parseStdoutEvents(capture.chunks);
      const queryEvents = events.filter((e) => e.request_id === reqId);
      assert.deepEqual(queryEvents.map((e) => e.event), ["system", "error"]);
      assert.strictEqual(queryEvents[1].message, "request canceled");
      // Single terminal for the query stream: no result ever arrives.
      assert.strictEqual(queryEvents.filter((e) => e.event === "result" || e.event === "error").length, 1);
      const cancelResult = events.find((e) => e.request_id === cancelReqId);
      assert.ok(cancelResult, "cancel command must confirm its own result");
      assert.strictEqual(cancelResult.event, "result");
      assert.strictEqual(cancelResult.content, `request ${reqId} canceled`);

      // Teardown ran exactly once through the shared lifecycle.
      assert.strictEqual(fake.disposes, 1);
      assert.strictEqual(fake.shutdowns, 1);
      assert.strictEqual(fake.unsubscribes, 1);
      assert.strictEqual(chatSessions.has(key), false);
      assert.strictEqual(activeRequests.has(reqId), false);
    } finally {
      capture.restore();
      await releaseTestState(key, [reqId, cancelReqId]);
    }
  });

  it("maps a PI SDK error state to a single sanitized error terminal", async () => {
    const key = chatKey(7104, 0, TEST_USER_ID);
    const reqId = "sdkerr-q1";
    const fake = createFakePiSession({
      sessionId: "sess-sdkerr",
      onPrompt: (c) => { c.setSdkError("provider returned 401 unauthorized"); },
    });
    setPiSessionFactoryForTests(async () => ({ session: fake.session }));
    const capture = captureStdout();
    try {
      await withTimeout(handleRequest(queryLine(reqId, 7104)), 10_000, "query");
      const events = parseStdoutEvents(capture.chunks);
      assert.deepEqual(events.map((e) => e.event), ["system", "error"]);
      assert.strictEqual(events[1].request_id, reqId);
      assert.strictEqual(events[1].message, "provider returned 401 unauthorized");
      assert.strictEqual(events.filter((e) => e.event === "result" || e.event === "error").length, 1);
    } finally {
      capture.restore();
      await releaseTestState(key, [reqId]);
    }
  });

  it("classifies a zero-token run with stopReason=error as a PI SDK error terminal", async () => {
    const key = chatKey(7105, 0, TEST_USER_ID);
    const reqId = "sdkerr-stop-q1";
    const fake = createFakePiSession({
      sessionId: "sess-sdkerr-stop",
      onPrompt: (c) => { c.setLastMessages([{ role: "assistant", stopReason: "error" }]); },
    });
    setPiSessionFactoryForTests(async () => ({ session: fake.session }));
    const capture = captureStdout();
    try {
      await withTimeout(handleRequest(queryLine(reqId, 7105)), 10_000, "query");
      const events = parseStdoutEvents(capture.chunks);
      assert.deepEqual(events.map((e) => e.event), ["system", "error"]);
      assert.strictEqual(events[1].message, "PI SDK error (stopReason=error, 0 tokens)");
      assert.strictEqual(events.filter((e) => e.event === "result" || e.event === "error").length, 1);
    } finally {
      capture.restore();
      await releaseTestState(key, [reqId]);
    }
  });

  it("turns a rejecting prompt into one error terminal and disposes the session", async () => {
    const key = chatKey(7106, 0, TEST_USER_ID);
    const reqId = "reject-q1";
    const fake = createFakePiSession({
      sessionId: "sess-reject",
      promptError: new Error("SDK stream connection reset"),
    });
    setPiSessionFactoryForTests(async () => ({ session: fake.session }));
    const capture = captureStdout();
    try {
      await withTimeout(handleRequest(queryLine(reqId, 7106)), 10_000, "query");
      const events = parseStdoutEvents(capture.chunks);
      assert.deepEqual(events.map((e) => e.event), ["system", "error"]);
      assert.strictEqual(events[1].message, "SDK stream connection reset");
      assert.strictEqual(events.filter((e) => e.event === "result" || e.event === "error").length, 1);
      assert.strictEqual(chatSessions.has(key), false);
      assert.strictEqual(fake.disposes, 1);
      assert.strictEqual(fake.shutdowns, 1);
    } finally {
      capture.restore();
      await releaseTestState(key, [reqId]);
    }
  });
});

// ── Task 1.2: invalid protocol inputs at the real NDJSON boundary ─────────
// The five rejection paths of handleRequest — oversized line, malformed JSON,
// schema-invalid request, unknown command and duplicate request_id — are
// characterized here against the same fake-session harness used above. Each
// invalid line must produce exactly the pre-extraction observable error line
// (spec scenario "Invalid request remains rejected") and must never reach PI
// session creation. These drive the real handleRequest entry — the same
// function the stdin loop calls — with raw NDJSON lines; the parser is never
// re-implemented in the test (gotchas/bridge-command-allowlist-mismatch:
// exercise the real TypeScript boundary, not a mock of it).

const DO_NOT_ECHO_SECRET = "sk-FAKE-SECRET-nao-ecoar-0123456789";

function countedSessionFactory(fake: FakePiSessionControl): { factory: PiSessionFactory; calls: () => number } {
  let calls = 0;
  const factory: PiSessionFactory = async () => {
    calls += 1;
    return { session: fake.session };
  };
  return { factory, calls: () => calls };
}

function assertSdkUntouched(fake: FakePiSessionControl, factoryCalls: () => number): void {
  assert.strictEqual(factoryCalls(), 0, "invalid input must never reach PI session creation");
  assert.strictEqual(fake.prompts.length, 0);
  assert.strictEqual(fake.binds, 0);
  assert.strictEqual(fake.subscriptions, 0);
  assert.strictEqual(fake.aborts, 0);
  assert.strictEqual(fake.disposes, 0);
  assert.strictEqual(fake.shutdowns, 0);
}

function assertSingleSanitizedError(
  capture: ReturnType<typeof captureStdout>,
  expected: { message: string; request_id?: string },
): void {
  const events = parseStdoutEvents(capture.chunks);
  assert.strictEqual(events.length, 1, `expected exactly one error line, got ${events.length}`);
  const event = events[0];
  assert.strictEqual(event.event, "error");
  assert.strictEqual(event.message, expected.message);
  // The sanitized envelope never carries fields from the rejected input.
  const expectedKeys = expected.request_id === undefined
    ? ["event", "message", "timestamp"]
    : ["event", "message", "request_id", "timestamp"];
  assert.deepStrictEqual(Object.keys(event).sort(), expectedKeys);
  if (expected.request_id === undefined) {
    assert.ok(!("request_id" in event), "untrusted input must not receive a request_id echo");
  } else {
    assert.strictEqual(event.request_id, expected.request_id);
  }
}

describe("invalid protocol inputs at the NDJSON boundary (task 1.2 characterization)", () => {
  it("rejects malformed JSON with a bounded error, no input echo and no SDK work", async () => {
    const key = chatKey(7111, 0, TEST_USER_ID);
    const fake = createFakePiSession({ sessionId: "sess-invalid-json" });
    const counted = countedSessionFactory(fake);
    setPiSessionFactoryForTests(counted.factory);
    // Raw control character inside the string plus an unterminated object:
    // JSON.parse must throw before any identity exists.
    const malformed = `{"command":"query","prompt":"${DO_NOT_ECHO_SECRET}\u0007","request_id":`;
    const capture = captureStdout();
    try {
      await withTimeout(handleRequest(malformed), 10_000, "malformed JSON");
      assertSingleSanitizedError(capture, { message: "invalid JSON" });
      const joined = capture.chunks.join("");
      assert.ok(!joined.includes(DO_NOT_ECHO_SECRET), "malformed input must never be echoed into the stream");
      assert.ok(!joined.includes("\u0007"), "control characters must not cross the NDJSON boundary");
      assertSdkUntouched(fake, counted.calls);
    } finally {
      capture.restore();
      await releaseTestState(key, []);
    }
  });

  it("rejects an oversized request with the exact size-limit error and bounded output", async () => {
    const key = chatKey(7112, 0, TEST_USER_ID);
    const reqId = "oversize-q1";
    const fake = createFakePiSession({ sessionId: "sess-oversize" });
    const counted = countedSessionFactory(fake);
    setPiSessionFactoryForTests(counted.factory);
    const oversized = JSON.stringify({
      command: "query",
      prompt: `${DO_NOT_ECHO_SECRET}${"x".repeat(300 * 1024)}`,
      request_id: reqId,
      options: { chat_id: 7112, thread_id: 0, user_id: TEST_USER_ID },
    });
    assert.ok(Buffer.byteLength(oversized, "utf8") > 256 * 1024, "fixture must exceed MAX_BRIDGE_REQUEST_BYTES");
    const capture = captureStdout();
    try {
      await withTimeout(handleRequest(oversized), 10_000, "oversized request");
      // The size gate runs before normal validation, but a safe request_id is
      // still correlated best-effort from the parsed object.
      assertSingleSanitizedError(capture, { message: "request exceeds maximum serialized size", request_id: reqId });
      const joined = capture.chunks.join("");
      assert.ok(!joined.includes(DO_NOT_ECHO_SECRET), "oversized payload must never be echoed");
      assert.ok(joined.length < 1024, "the rejection line must stay bounded");
      assertSdkUntouched(fake, counted.calls);
    } finally {
      capture.restore();
      await releaseTestState(key, [reqId]);
    }
  });

  it("rejects a schema-invalid request with the generic sanitized error correlated by request_id", async () => {
    const key = chatKey(7113, 0, TEST_USER_ID);
    const reqId = "invalid-q1";
    const fake = createFakePiSession({ sessionId: "sess-invalid-request" });
    const counted = countedSessionFactory(fake);
    setPiSessionFactoryForTests(counted.factory);
    // prompt: 42 fails "'prompt' must be a string"; the extra field must not leak.
    const invalid = JSON.stringify({
      command: "query",
      prompt: 42,
      request_id: reqId,
      diagnostic_note: DO_NOT_ECHO_SECRET,
      options: { chat_id: 7113, thread_id: 0, user_id: TEST_USER_ID },
    });
    const capture = captureStdout();
    try {
      await withTimeout(handleRequest(invalid), 10_000, "invalid request");
      assertSingleSanitizedError(capture, { message: "invalid bridge request", request_id: reqId });
      const joined = capture.chunks.join("");
      assert.ok(!joined.includes(DO_NOT_ECHO_SECRET), "rejected request fields must never be echoed");
      assertSdkUntouched(fake, counted.calls);
    } finally {
      capture.restore();
      await releaseTestState(key, [reqId]);
    }
  });

  it("rejects an unknown command with the same sanitized error as any invalid request", async () => {
    const key = chatKey(7114, 0, TEST_USER_ID);
    const reqId = "unknown-cmd-q1";
    const fake = createFakePiSession({ sessionId: "sess-unknown-cmd" });
    const counted = countedSessionFactory(fake);
    setPiSessionFactoryForTests(counted.factory);
    // "exec" is not in BRIDGE_COMMANDS: fail closed before any dispatch.
    const line = JSON.stringify({
      command: "exec",
      prompt: DO_NOT_ECHO_SECRET,
      request_id: reqId,
      options: { chat_id: 7114, thread_id: 0, user_id: TEST_USER_ID },
    });
    const capture = captureStdout();
    try {
      await withTimeout(handleRequest(line), 10_000, "unknown command");
      // Same observable rejection as a schema-invalid request (spec scenario
      // "Invalid request remains rejected"): generic sanitized error, no SDK.
      assertSingleSanitizedError(capture, { message: "invalid bridge request", request_id: reqId });
      const joined = capture.chunks.join("");
      assert.ok(!joined.includes(DO_NOT_ECHO_SECRET), "unknown-command payload must never be echoed");
      assertSdkUntouched(fake, counted.calls);
    } finally {
      capture.restore();
      await releaseTestState(key, [reqId]);
    }
  });

  it("rejects a duplicate request_id in flight without breaking the original stream", async () => {
    const key = chatKey(7115, 0, TEST_USER_ID);
    const reqId = "dup-q1";
    const fake = createFakePiSession({ sessionId: "sess-dup", gatedPrompt: true });
    const counted = countedSessionFactory(fake);
    setPiSessionFactoryForTests(counted.factory);
    const capture = captureStdout();
    try {
      const queryDone = handleRequest(queryLine(reqId, 7115));
      await withTimeout(fake.promptStarted(), 10_000, "original prompt start");
      const originalHandle = activeRequests.get(reqId);
      assert.ok(originalHandle, "the original query must own its request_id while in flight");

      // Same request_id again while the original prompt is still gated.
      await withTimeout(handleRequest(queryLine(reqId, 7115)), 10_000, "duplicate request");
      // The guard must not replace the cancellation handle of the first stream.
      assert.strictEqual(activeRequests.get(reqId), originalHandle);

      // Complete the original run as a valid completion.
      fake.stats.input = 10;
      fake.stats.output = 5;
      fake.stats.assistantMessages = 1;
      fake.setLastAssistantText("ok");
      fake.releasePrompt();
      await withTimeout(queryDone, 10_000, "original query after duplicate");

      const events = parseStdoutEvents(capture.chunks).filter((e) => e.request_id === reqId);
      // system (session envelope) -> duplicate rejection -> original result.
      assert.deepEqual(events.map((e) => e.event), ["system", "error", "result"]);
      assert.strictEqual(events[1].message, "duplicate request_id");
      assert.strictEqual(events[1].request_id, reqId);
      // The original stream keeps its single result terminal; the duplicate
      // error is the rejection of the second line, not a second terminal.
      assert.strictEqual(events.filter((e) => e.event === "result").length, 1);
      assert.strictEqual(events[2].content, "ok");

      // Exactly one session creation and one prompt: the duplicate added no
      // SDK work and the original released its request_id normally.
      assert.strictEqual(counted.calls(), 1);
      assert.strictEqual(fake.prompts.length, 1);
      assert.strictEqual(fake.binds, 1);
      assert.strictEqual(fake.subscriptions, 1);
      assert.strictEqual(fake.unsubscribes, 0);
      assert.strictEqual(fake.disposes, 0);
      assert.strictEqual(activeRequests.has(reqId), false);
    } finally {
      capture.restore();
      await releaseTestState(key, [reqId]);
    }
  });
});
