import { describe, it } from "node:test";
import assert from "node:assert";
import {
  activeRequests,
  cancelActiveBridgeRequest,
  chatKey,
  chatSessionOwners,
  chatSessions,
  claimChatSessionOwner,
  cleanupChatSession,
  createBridgeSessionRequestLifecycle,
  createQueryCancellationLifecycle,
  emitQueryFailureTerminal,
  handleAbort,
  registerSessionIfOwner,
  validateBridgeRequest,
} from "./index.ts";
import type {
  ActiveRequest,
  BridgeSession,
  BridgeSessionRequestLifecycle,
  ChatSessionState,
  QueryCancellationLifecycle,
} from "./index.ts";

interface CapturedEvent {
  event: string;
  message?: unknown;
  content?: unknown;
  [key: string]: unknown;
}

interface Deferred<T> {
  promise: Promise<T>;
  resolve: (value: T | PromiseLike<T>) => void;
  reject: (reason?: unknown) => void;
}

function deferred<T>(): Deferred<T> {
  let resolve!: Deferred<T>["resolve"];
  let reject!: Deferred<T>["reject"];
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

interface FakeBridgeSessionControl {
  session: BridgeSession & { abort(): Promise<void> };
  abortCalls: () => number;
  disposeCalls: () => number;
  cleanupEmitCalls: () => number;
  cleanupStarted?: Deferred<void>;
}

function fakeBridgeSession(options: {
  abortStarted?: Deferred<void>;
  abortGate?: Deferred<void>;
  cleanupGate?: Deferred<void>;
} = {}): FakeBridgeSessionControl {
  let abortCalls = 0;
  let disposeCalls = 0;
  let cleanupEmitCalls = 0;
  const cleanupStarted = options.cleanupGate ? deferred<void>() : undefined;
  const session = {
    bindExtensions: async () => {},
    extensionRunner: {
      emit: async () => {
        cleanupEmitCalls += 1;
        if (cleanupStarted) cleanupStarted.resolve();
        if (options.cleanupGate) await options.cleanupGate.promise;
        return undefined;
      },
    },
    dispose: () => {
      disposeCalls += 1;
    },
    abort: async () => {
      abortCalls += 1;
      options.abortStarted?.resolve();
      if (options.abortGate) await options.abortGate.promise;
    },
  };
  return {
    session,
    abortCalls: () => abortCalls,
    disposeCalls: () => disposeCalls,
    cleanupEmitCalls: () => cleanupEmitCalls,
    cleanupStarted,
  };
}

async function trackFakeSession(session: BridgeSession): Promise<BridgeSessionRequestLifecycle> {
  const lifecycle = createBridgeSessionRequestLifecycle();
  await lifecycle.createSession(async () => ({ session }));
  return lifecycle;
}

async function installTestQuery(args: {
  reqId: string;
  key: string;
  session: BridgeSession;
  sessionLifecycle: BridgeSessionRequestLifecycle;
  events: CapturedEvent[];
}): Promise<{ owner: symbol; lifecycle: QueryCancellationLifecycle }> {
  const owner = claimChatSessionOwner(args.key);
  let active: ActiveRequest | undefined;
  const lifecycle = createQueryCancellationLifecycle({
    emitTerminal: (event) => {
      args.events.push({ request_id: args.reqId, ...event } as CapturedEvent);
    },
    cleanup: () => Promise.all([cleanupChatSession(args.key, owner), args.sessionLifecycle.cancel()]).then(() => undefined),
    release: () => {
      if (active && activeRequests.get(args.reqId) === active) activeRequests.delete(args.reqId);
    },
  });
  active = {
    cancel: (reason) => lifecycle.cancel(reason),
    abort: (runAbort) => lifecycle.abort(runAbort),
  };
  activeRequests.set(args.reqId, active);
  const cs: ChatSessionState = {
    session: args.session as unknown as ChatSessionState["session"],
    owner,
    sessionId: `session-${args.reqId}`,
    sessionFile: undefined,
    currentReqId: args.reqId,
    cwd: "/tmp/query-cancellation-test",
    unsubPersistent: () => {},
    createdAt: Date.now(),
  };
  if (!registerSessionIfOwner(chatSessionOwners, chatSessions, args.key, owner, cs)) {
    throw new Error("failed to register test chat session");
  }
  return { owner, lifecycle };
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

async function runAbortRequest(reqId: string, chatId: number, target?: string): Promise<CapturedEvent[]> {
  const capture = captureStdout();
  try {
    await handleAbort({
      request_id: reqId,
      ...(target !== undefined ? { target_request_id: target } : {}),
      options: { chat_id: chatId, thread_id: 0, user_id: 1234 },
    } as never);
  } finally {
    capture.restore();
  }
  return parseStdoutEvents(capture.chunks);
}

function releaseTestGlobals(keys: string[], reqIds: string[]): void {
  for (const reqId of reqIds) activeRequests.delete(reqId);
  for (const key of keys) {
    chatSessions.delete(key);
    chatSessionOwners.delete(key);
  }
}

function newLifecycle(deps: {
  emitted: CapturedEvent[];
  disposed?: string[];
  session?: { id: string };
  onCleanup?: () => Promise<void>;
  onRelease?: () => void;
}): QueryCancellationLifecycle {
  return createQueryCancellationLifecycle({
    emitTerminal: (event) => deps.emitted.push(event as CapturedEvent),
    cleanup: async () => {
      if (deps.disposed && deps.session) deps.disposed.push(deps.session.id);
      if (deps.onCleanup) await deps.onCleanup();
    },
    release: () => deps.onRelease?.(),
  });
}

describe("query cancellation lifecycle", () => {
  it("correlated abort with stopReason=aborted and zero tokens/no provider terminal emits one cancellation terminal", async () => {
    const emitted: CapturedEvent[] = [];
    const lifecycle = newLifecycle({ emitted });
    lifecycle.markAbortIntent();
    assert.strictEqual(lifecycle.isAbortIntent(), true);

    const decision = lifecycle.classifyCompletion({
      stopReason: "aborted",
      zeroTokens: true,
      turnCount: 0,
      assistantMessages: 0,
    });
    assert.strictEqual(decision.intentionalAbort, true);
    assert.strictEqual(decision.errorMessage, undefined);

    assert.strictEqual(lifecycle.emitTerminalOnce({ event: "error", message: "request canceled" }), true);
    assert.strictEqual(lifecycle.emitTerminalOnce({ event: "error", message: "duplicate" }), false);
    assert.strictEqual(emitted.length, 1);
    assert.strictEqual(emitted[0].message, "request canceled");
    assert.doesNotMatch(String(emitted[0].message), /no work|0 tokens|zero/i);
  });

  it("correlated abort with exact PI stream-end signature stays intentional", () => {
    const signature = "OpenAI Responses stream ended before a terminal response event";
    const cases: Array<{ name: string; evidence: Record<string, unknown> }> = [
      {
        name: "piError",
        evidence: { piError: signature, stopReason: "aborted", zeroTokens: true, turnCount: 0, assistantMessages: 0 },
      },
      {
        name: "lastErrorMsg",
        evidence: { lastErrorMsg: signature, stopReason: "aborted", zeroTokens: true, turnCount: 0, assistantMessages: 0 },
      },
      {
        name: "both fields",
        evidence: { piError: signature, lastErrorMsg: signature, stopReason: "aborted", zeroTokens: true, turnCount: 0, assistantMessages: 0 },
      },
      {
        name: "with work counted",
        evidence: { piError: signature, stopReason: "aborted", zeroTokens: false, turnCount: 1, assistantMessages: 1 },
      },
    ];
    for (const testCase of cases) {
      const emitted: CapturedEvent[] = [];
      const lifecycle = newLifecycle({ emitted });
      lifecycle.markAbortIntent();
      const decision = lifecycle.classifyCompletion(testCase.evidence as never);
      assert.strictEqual(decision.intentionalAbort, true, testCase.name);
      assert.strictEqual(decision.errorMessage, undefined, testCase.name);
      assert.strictEqual(lifecycle.emitTerminalOnce({ event: "error", message: "request canceled" }), true, testCase.name);
      assert.strictEqual(lifecycle.emitTerminalOnce({ event: "error", message: "request canceled" }), false, testCase.name);
      assert.strictEqual(emitted.length, 1, testCase.name);
      assert.strictEqual(emitted[0].message, "request canceled", testCase.name);
      assert.doesNotMatch(String(emitted[0].message), /no work|0 tokens|zero/i, testCase.name);
    }
  });

  it("conflicting piError and lastErrorMsg preserve the real diagnostic in both orders", () => {
    const signature = "OpenAI Responses stream ended before a terminal response event";
    const cases = [
      { name: "signature in piError", piError: signature, lastErrorMsg: "provider failed" },
      { name: "signature in lastErrorMsg", piError: "provider failed", lastErrorMsg: signature },
    ];
    for (const testCase of cases) {
      const emitted: CapturedEvent[] = [];
      const lifecycle = newLifecycle({ emitted });
      lifecycle.markAbortIntent();
      const decision = lifecycle.classifyCompletion({
        piError: testCase.piError,
        lastErrorMsg: testCase.lastErrorMsg,
        stopReason: "aborted",
        zeroTokens: true,
        turnCount: 0,
        assistantMessages: 0,
      });
      assert.strictEqual(decision.intentionalAbort, false, testCase.name);
      assert.strictEqual(decision.errorMessage, "provider failed", testCase.name);
      assert.strictEqual(lifecycle.emitTerminalOnce({ event: "error", message: decision.errorMessage }), true, testCase.name);
      assert.strictEqual(emitted.length, 1, testCase.name);
      assert.strictEqual(emitted[0].message, "provider failed", testCase.name);
    }
  });

  it("exact signature without correlation or with different stopReason stays an error", () => {
    const signature = "OpenAI Responses stream ended before a terminal response event";
    const uncorrelated = newLifecycle({ emitted: [] });
    const uncorrelatedDecision = uncorrelated.classifyCompletion({
      piError: signature,
      stopReason: "aborted",
      zeroTokens: true,
      turnCount: 0,
      assistantMessages: 0,
    });
    assert.strictEqual(uncorrelatedDecision.intentionalAbort, false);
    assert.strictEqual(uncorrelatedDecision.errorMessage, signature);

    for (const stopReason of ["error", "end_turn", undefined]) {
      const lifecycle = newLifecycle({ emitted: [] });
      lifecycle.markAbortIntent();
      const decision = lifecycle.classifyCompletion({
        piError: signature,
        stopReason,
        zeroTokens: false,
        turnCount: 1,
        assistantMessages: 1,
      });
      assert.strictEqual(decision.intentionalAbort, false, String(stopReason));
      assert.strictEqual(decision.errorMessage, signature, String(stopReason));
    }
  });

  it("similar messages and real rejections remain errors after correlated abort", () => {
    const signature = "OpenAI Responses stream ended before a terminal response event";
    const similar = [
      `${signature}.`,
      `${signature} `,
      ` ${signature}`,
      signature.toLowerCase(),
      "OpenAI Responses stream ended before terminal response event",
    ];
    for (const message of similar) {
      const lifecycle = newLifecycle({ emitted: [] });
      lifecycle.markAbortIntent();
      const decision = lifecycle.classifyCompletion({
        lastErrorMsg: message,
        stopReason: "aborted",
        zeroTokens: true,
        turnCount: 0,
        assistantMessages: 0,
      });
      assert.strictEqual(decision.intentionalAbort, false, message);
      assert.strictEqual(decision.errorMessage, message, message);
    }

    const emitted: CapturedEvent[] = [];
    const logLines: string[] = [];
    const lifecycle = newLifecycle({ emitted });
    lifecycle.markAbortIntent();
    emitQueryFailureTerminal(lifecycle, new Error(signature), (raw) => logLines.push(raw));
    assert.deepStrictEqual(logLines, [signature]);
    assert.strictEqual(emitted.length, 1);
    assert.strictEqual(emitted[0].event, "error");
    assert.strictEqual(emitted[0].message, signature);
  });

  it("real error evidence wins over correlated abort", async () => {
    const cases: Array<{ name: string; evidence: Record<string, unknown>; pattern: RegExp }> = [
      {
        name: "errorMessage",
        evidence: { piError: "provider failed", stopReason: "aborted", zeroTokens: true, turnCount: 0, assistantMessages: 0 },
        pattern: /provider failed/,
      },
      {
        name: "lastErrorMsg",
        evidence: { lastErrorMsg: "last assistant error", stopReason: "aborted", zeroTokens: true, turnCount: 0, assistantMessages: 0 },
        pattern: /last assistant error/,
      },
      {
        name: "stopReason=error",
        evidence: { stopReason: "error", zeroTokens: true, turnCount: 0, assistantMessages: 0 },
        pattern: /stopReason=error/,
      },
      {
        name: "silent failure",
        evidence: { stopReason: undefined, zeroTokens: true, turnCount: 1, assistantMessages: 0 },
        pattern: /0 tokens/,
      },
    ];
    for (const testCase of cases) {
      const emitted: CapturedEvent[] = [];
      const lifecycle = newLifecycle({ emitted });
      lifecycle.markAbortIntent();
      const decision = lifecycle.classifyCompletion(testCase.evidence as never);
      assert.strictEqual(decision.intentionalAbort, false, testCase.name);
      assert.match(String(decision.errorMessage), testCase.pattern, testCase.name);
      assert.strictEqual(lifecycle.emitTerminalOnce({ event: "error", message: decision.errorMessage }), true, testCase.name);
      assert.strictEqual(lifecycle.emitTerminalOnce({ event: "error", message: "duplicate" }), false, testCase.name);
      assert.strictEqual(emitted.length, 1, testCase.name);
    }
  });

  it("uncorrelated abort keeps failure checks", async () => {
    const emitted: CapturedEvent[] = [];
    const lifecycle = newLifecycle({ emitted });
    assert.strictEqual(lifecycle.isAbortIntent(), false);
    const noWork = lifecycle.classifyCompletion({
      stopReason: "aborted",
      zeroTokens: true,
      turnCount: 0,
      assistantMessages: 0,
    });
    assert.strictEqual(noWork.intentionalAbort, false);
    assert.match(String(noWork.errorMessage), /no work done/);

    const silent = lifecycle.classifyCompletion({
      stopReason: "aborted",
      zeroTokens: true,
      turnCount: 1,
      assistantMessages: 0,
    });
    assert.strictEqual(silent.intentionalAbort, false);
    assert.match(String(silent.errorMessage), /0 tokens/);
  });

  it("abort then cancel converge to one terminal, one cleanup, and a working successor", async () => {
    const emitted: CapturedEvent[] = [];
    const disposed: string[] = [];
    const active = new Set<string>(["req-1"]);
    let owner = "owner-1";
    const abortStarted = deferred<void>();
    const abortGate = deferred<void>();
    let abortCalls = 0;
    const session = { id: "session-1" };
    const lifecycle = newLifecycle({
      emitted,
      disposed,
      session,
      onCleanup: async () => {
        if (owner === "owner-1") owner = "";
      },
      onRelease: () => active.delete("req-1"),
    });
    const abortPromise = lifecycle.abort(async () => {
      abortCalls += 1;
      abortStarted.resolve();
      await abortGate.promise;
    });
    await abortStarted.promise;
    const cancelPromise = lifecycle.cancel("request canceled");
    abortGate.resolve();
    await Promise.all([abortPromise, cancelPromise]);

    assert.strictEqual(abortCalls, 1);
    assert.strictEqual(emitted.length, 1);
    assert.strictEqual(emitted[0].event, "error");
    assert.strictEqual(emitted[0].message, "request canceled");
    assert.deepStrictEqual(disposed, ["session-1"]);
    assert.strictEqual(active.size, 0);
    assert.strictEqual(owner, "");
    assert.strictEqual(lifecycle.isCanceled(), true);

    owner = "owner-2";
    const successorEmitted: CapturedEvent[] = [];
    const successorDisposed: string[] = [];
    const successor = newLifecycle({
      emitted: successorEmitted,
      disposed: successorDisposed,
      session: { id: "session-2" },
      onRelease: () => active.delete("req-2"),
    });
    assert.strictEqual(successor.emitTerminalOnce({ event: "result", content: "successor done" }), true);
    assert.strictEqual(successor.emitTerminalOnce({ event: "result", content: "duplicate" }), false);
    assert.strictEqual(successorEmitted.length, 1);
    assert.strictEqual(successorEmitted[0].event, "result");
    assert.deepStrictEqual(successorDisposed, []);
  });

  it("cancel then abort does not re-emit, re-clean, or discard the successor session", async () => {
    const emitted: CapturedEvent[] = [];
    const disposed: string[] = [];
    const active = new Set<string>(["req-old"]);
    let owner = "owner-old";
    const session = { id: "session-old" };
    const lifecycle = newLifecycle({
      emitted,
      disposed,
      session,
      onCleanup: async () => {
        if (owner === "owner-old") owner = "";
      },
      onRelease: () => active.delete("req-old"),
    });
    await lifecycle.cancel("request canceled");
    assert.strictEqual(emitted.length, 1);
    assert.strictEqual(disposed.length, 1);
    assert.strictEqual(active.size, 0);
    assert.strictEqual(owner, "");

    owner = "owner-successor";
    const successorEmitted: CapturedEvent[] = [];
    const successorDisposed: string[] = [];
    let successorCleaned = 0;
    const successor = newLifecycle({
      emitted: successorEmitted,
      disposed: successorDisposed,
      session: { id: "session-successor" },
      onCleanup: async () => {
        successorCleaned += 1;
      },
      onRelease: () => active.delete("req-successor"),
    });
    let lateAbortCalls = 0;
    await lifecycle.abort(async () => {
      lateAbortCalls += 1;
    });
    assert.strictEqual(lateAbortCalls, 0);
    assert.strictEqual(emitted.length, 1);
    assert.deepStrictEqual(disposed, ["session-old"]);
    assert.strictEqual(successorCleaned, 0);
    assert.strictEqual(owner, "owner-successor");

    assert.strictEqual(successor.emitTerminalOnce({ event: "result", content: "new query done" }), true);
    assert.strictEqual(successorEmitted.length, 1);
    assert.strictEqual(successorEmitted[0].content, "new query done");
    assert.strictEqual(successorCleaned, 0);
  });

  it("real wiring: cancel with gated cleanup, abort during cleanup, and successor query in same chat", async () => {
    const key = chatKey(9001, 0, 1234);
    const req1 = "real-cancel-order-1";
    const events1: CapturedEvent[] = [];
    const cleanupGate = deferred<void>();
    const fake1 = fakeBridgeSession({ cleanupGate });
    const sessionLifecycle1 = await trackFakeSession(fake1.session);
    const query1 = await installTestQuery({ reqId: req1, key, session: fake1.session, sessionLifecycle: sessionLifecycle1, events: events1 });
    const req2 = "real-successor-1";
    try {
      const cancelPromise = cancelActiveBridgeRequest(req1, "request canceled");
      await fake1.cleanupStarted!.promise;
      assert.strictEqual(events1.length, 1);
      assert.strictEqual(events1[0].event, "error");
      assert.match(String(events1[0].message), /request canceled/);
      assert.strictEqual(fake1.disposeCalls(), 0);
      assert.strictEqual(activeRequests.has(req1), false);
      assert.strictEqual(chatSessions.has(key), false);

      const abortCapture = captureStdout();
      try {
        await handleAbort({
          request_id: "abort-during-cleanup",
          target_request_id: req1,
          options: { chat_id: 9001, thread_id: 0, user_id: 1234 },
        } as never);
      } finally {
        abortCapture.restore();
      }
      const abortEvents = parseStdoutEvents(abortCapture.chunks);
      assert.strictEqual(abortEvents.length, 1);
      assert.strictEqual(abortEvents[0].event, "result");
      assert.strictEqual(abortEvents[0].content, "no active session");
      assert.strictEqual(fake1.abortCalls(), 0);

      await query1.lifecycle.abort(() => fake1.session.abort());
      assert.strictEqual(fake1.abortCalls(), 0);

      cleanupGate.resolve();
      await cancelPromise;
      assert.strictEqual(fake1.disposeCalls(), 1);
      assert.strictEqual(fake1.cleanupEmitCalls(), 1);
      assert.strictEqual(events1.length, 1);

      const events2: CapturedEvent[] = [];
      const fake2 = fakeBridgeSession();
      const sessionLifecycle2 = await trackFakeSession(fake2.session);
      const query2 = await installTestQuery({ reqId: req2, key, session: fake2.session, sessionLifecycle: sessionLifecycle2, events: events2 });
      try {
        assert.strictEqual(registerSessionIfOwner(chatSessionOwners, chatSessions, key, query1.owner, {} as ChatSessionState), false);
        assert.strictEqual(query1.lifecycle.emitTerminalOnce({ event: "result", content: "late" }), false);
        await cleanupChatSession(key, query1.owner);
        assert.strictEqual(fake2.disposeCalls(), 0);
        assert.strictEqual(query2.lifecycle.emitTerminalOnce({ event: "result", content: "successor ok", session_id: "session2" }), true);
        assert.strictEqual(events2.length, 1);
        assert.strictEqual(events2[0].event, "result");
        assert.strictEqual(events2[0].content, "successor ok");
        assert.strictEqual(fake2.disposeCalls(), 0);
        assert.strictEqual(fake2.abortCalls(), 0);
        assert.strictEqual(chatSessions.get(key)?.currentReqId, req2);
      } finally {
        releaseTestGlobals([key], [req2]);
      }
    } finally {
      releaseTestGlobals([key], [req1, req2]);
      await sessionLifecycle1.cancel();
    }
  });

  it("real wiring: abort in flight then cancel converges once and preserves successor", async () => {
    const key = chatKey(9002, 0, 1234);
    const req1 = "real-abort-order-1";
    const events1: CapturedEvent[] = [];
    const abortStarted = deferred<void>();
    const abortGate = deferred<void>();
    const fake1 = fakeBridgeSession({ abortStarted, abortGate });
    const sessionLifecycle1 = await trackFakeSession(fake1.session);
    const query1 = await installTestQuery({ reqId: req1, key, session: fake1.session, sessionLifecycle: sessionLifecycle1, events: events1 });
    const req2 = "real-successor-2";
    const capture = captureStdout();
    let abortPromise: Promise<void> | undefined;
    try {
      abortPromise = handleAbort({
        request_id: "abort-inflight",
        target_request_id: req1,
        options: { chat_id: 9002, thread_id: 0, user_id: 1234 },
      } as never);
      await abortStarted.promise;
      const cancelPromise = cancelActiveBridgeRequest(req1, "request canceled");
      await cancelPromise;
      assert.strictEqual(fake1.abortCalls(), 1);
      assert.strictEqual(fake1.disposeCalls(), 1);
      assert.strictEqual(events1.length, 1);
      assert.strictEqual(events1[0].event, "error");
      assert.match(String(events1[0].message), /request canceled/);

      const events2: CapturedEvent[] = [];
      const fake2 = fakeBridgeSession();
      const sessionLifecycle2 = await trackFakeSession(fake2.session);
      const query2 = await installTestQuery({ reqId: req2, key, session: fake2.session, sessionLifecycle: sessionLifecycle2, events: events2 });
      try {
        assert.strictEqual(query2.lifecycle.emitTerminalOnce({ event: "result", content: "successor after abort" }), true);
        assert.strictEqual(events2.length, 1);
        abortGate.resolve();
        await abortPromise;
        capture.restore();
        const abortEvents = parseStdoutEvents(capture.chunks);
        assert.strictEqual(abortEvents.length, 1);
        assert.strictEqual(abortEvents[0].event, "result");
        assert.strictEqual(abortEvents[0].content, "session aborted");
        assert.strictEqual(fake1.disposeCalls(), 1);
        assert.strictEqual(fake1.cleanupEmitCalls(), 1);
        assert.strictEqual(events1.length, 1);
        assert.strictEqual(fake2.disposeCalls(), 0);
        assert.strictEqual(fake2.abortCalls(), 0);
        assert.strictEqual(chatSessions.get(key)?.currentReqId, req2);
      } finally {
        releaseTestGlobals([key], [req2]);
      }
    } finally {
      capture.restore();
      releaseTestGlobals([key], [req1, req2]);
      await sessionLifecycle1.cancel();
    }
  });

  it("real wiring: prompt rejection after abort preserves the real error terminal", async () => {
    const key = chatKey(9003, 0, 1234);
    const req1 = "real-prompt-reject-1";
    const events1: CapturedEvent[] = [];
    const abortStarted = deferred<void>();
    const abortGate = deferred<void>();
    const fake1 = fakeBridgeSession({ abortStarted, abortGate });
    const sessionLifecycle1 = await trackFakeSession(fake1.session);
    const query1 = await installTestQuery({ reqId: req1, key, session: fake1.session, sessionLifecycle: sessionLifecycle1, events: events1 });
    const capture = captureStdout();
    let abortPromise: Promise<void> | undefined;
    try {
      abortPromise = handleAbort({
        request_id: "abort-before-reject",
        target_request_id: req1,
        options: { chat_id: 9003, thread_id: 0, user_id: 1234 },
      } as never);
      await abortStarted.promise;
      const logLines: string[] = [];
      emitQueryFailureTerminal(query1.lifecycle, new Error("provider failed after abort"), (raw) => logLines.push(raw));
      assert.deepStrictEqual(logLines, ["provider failed after abort"]);
      assert.strictEqual(events1.length, 1);
      assert.strictEqual(events1[0].event, "error");
      assert.match(String(events1[0].message), /provider failed after abort/);
      assert.doesNotMatch(String(events1[0].message), /no work|0 tokens|request canceled/);
      emitQueryFailureTerminal(query1.lifecycle, new Error("duplicate failure"), (raw) => logLines.push(raw));
      assert.strictEqual(logLines.length, 1);
      assert.strictEqual(events1.length, 1);

      abortGate.resolve();
      await abortPromise;
      capture.restore();
      const abortEvents = parseStdoutEvents(capture.chunks);
      assert.strictEqual(abortEvents.length, 1);
      assert.strictEqual(abortEvents[0].event, "result");
      assert.strictEqual(abortEvents[0].content, "session aborted");
      assert.strictEqual(fake1.abortCalls(), 1);
      assert.strictEqual(fake1.disposeCalls(), 1);
      assert.strictEqual(events1.length, 1);
      assert.match(String(events1[0].message), /provider failed after abort/);
    } finally {
      capture.restore();
      releaseTestGlobals([key], [req1]);
      await sessionLifecycle1.cancel();
    }
  });

  it("real wiring: stale abort for canceled A does not abort or mark successor B; correct target works", async () => {
    const key = chatKey(9004, 0, 1234);
    const reqA = "real-target-A";
    const eventsA: CapturedEvent[] = [];
    const fakeA = fakeBridgeSession();
    const lifecycleA = await trackFakeSession(fakeA.session);
    await installTestQuery({ reqId: reqA, key, session: fakeA.session, sessionLifecycle: lifecycleA, events: eventsA });
    try {
      await cancelActiveBridgeRequest(reqA, "request canceled");
      assert.strictEqual(eventsA.length, 1);
      assert.strictEqual(eventsA[0].event, "error");
      assert.strictEqual(fakeA.disposeCalls(), 1);

      const reqB = "real-target-B";
      const eventsB: CapturedEvent[] = [];
      const fakeB = fakeBridgeSession();
      const lifecycleB = await trackFakeSession(fakeB.session);
      const queryB = await installTestQuery({ reqId: reqB, key, session: fakeB.session, sessionLifecycle: lifecycleB, events: eventsB });
      try {
        const validation = validateBridgeRequest({
          command: "abort",
          request_id: "abort-no-target",
          options: { chat_id: 9004, thread_id: 0, user_id: 1234 },
        });
        assert.strictEqual(validation.ok, false);
        const noTargetEvents = await runAbortRequest("abort-no-target", 9004);
        assert.strictEqual(noTargetEvents.length, 1);
        assert.strictEqual(fakeB.abortCalls(), 0);

        const staleEvents = await runAbortRequest("abort-stale-A", 9004, reqA);
        assert.strictEqual(staleEvents.length, 1);
        assert.strictEqual(staleEvents[0].event, "result");
        assert.strictEqual(staleEvents[0].content, "no active session");
        assert.strictEqual(fakeB.abortCalls(), 0);
        assert.strictEqual(fakeB.disposeCalls(), 0);
        assert.strictEqual(fakeB.cleanupEmitCalls(), 0);
        assert.strictEqual(queryB.lifecycle.isAbortIntent(), false);
        assert.strictEqual(queryB.lifecycle.isCanceled(), false);
        assert.strictEqual(chatSessions.get(key)?.currentReqId, reqB);
        assert.strictEqual(activeRequests.has(reqB), true);

        assert.strictEqual(queryB.lifecycle.emitTerminalOnce({ event: "result", content: "B completed normally" }), true);
        assert.strictEqual(eventsB.length, 1);
        assert.strictEqual(eventsB[0].event, "result");
        assert.strictEqual(eventsB[0].content, "B completed normally");
        assert.strictEqual(fakeB.abortCalls(), 0);
        assert.strictEqual(fakeB.disposeCalls(), 0);
        assert.strictEqual(queryB.lifecycle.isAbortIntent(), false);

        await cleanupChatSession(key);
        const reqC = "real-target-C";
        const eventsC: CapturedEvent[] = [];
        const fakeC = fakeBridgeSession();
        const lifecycleC = await trackFakeSession(fakeC.session);
        const queryC = await installTestQuery({ reqId: reqC, key, session: fakeC.session, sessionLifecycle: lifecycleC, events: eventsC });
        try {
          const correctEvents = await runAbortRequest("abort-correct-C", 9004, reqC);
          assert.strictEqual(correctEvents.length, 1);
          assert.strictEqual(correctEvents[0].event, "result");
          assert.strictEqual(correctEvents[0].content, "session aborted");
          assert.strictEqual(fakeC.abortCalls(), 1);
          assert.strictEqual(fakeC.disposeCalls(), 1);
          assert.strictEqual(queryC.lifecycle.isAbortIntent(), true);
          assert.strictEqual(activeRequests.has(reqC), false);
        } finally {
          releaseTestGlobals([key], [reqC]);
          await lifecycleC.cancel();
        }
      } finally {
        releaseTestGlobals([key], [reqB]);
        await lifecycleB.cancel();
      }
    } finally {
      releaseTestGlobals([key], [reqA]);
      await lifecycleA.cancel();
    }
  });
});
