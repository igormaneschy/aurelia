import { describe, it } from "node:test";
import assert from "node:assert";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { redactSDKError, SESSION_RESUME_MISSING, SessionResumeMissingError, productionSessionManagerDeps, resolveSessionManagerWith, StdoutEmissionBudget, cancelActiveBridgeRequest, createGetSessionStatsRequestLifecycle, createPiSessionSerializer, registerGetSessionStatsRequest } from "./index.ts";
import type { GetSessionStatsRequestLifecycle } from "./index.ts";
import { createQueryRequest } from "./query.ts";
interface FakeSession {
  id: string;
}
type CapturedEvent = {
  event: string;
  request_id?: string;
  content?: unknown;
  message?: unknown;
  [key: string]: unknown;
};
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
async function flushMicrotasks(count = 4): Promise<void> {
  for (let i = 0; i < count; i += 1) await Promise.resolve();
}
async function cancelsStatsBeforeCreationStarts(): Promise<void> {
  const emitted: CapturedEvent[] = [];
  let createCalls = 0, bindCalls = 0, readCalls = 0, disposeCalls = 0;
  const lifecycle = createGetSessionStatsRequestLifecycle<FakeSession>({
    createSession: async () => {
      createCalls += 1;
      return { id: "s1" };
    },
    bindSession: async () => { bindCalls += 1; },
    readStats: async () => {
      readCalls += 1;
      return '{"session_id":"s1"}';
    },
    disposeSession: async () => { disposeCalls += 1; },
    emit: (event) => emitted.push(event),
  });
  await lifecycle.cancel();
  await lifecycle.run();
  assert.strictEqual(createCalls, 0);
  assert.strictEqual(bindCalls, 0);
  assert.strictEqual(readCalls, 0);
  assert.strictEqual(disposeCalls, 0);
  assert.deepStrictEqual(emitted, []);
}
async function cancelsStatsDuringNonAbortableCreation(): Promise<void> {
  const created = deferred<FakeSession>();
  const createStarted = deferred<void>();
  const emitted: CapturedEvent[] = [];
  let bindCalls = 0, readCalls = 0, disposeCalls = 0;
  let disposed: FakeSession | undefined;
  const lifecycle = createGetSessionStatsRequestLifecycle<FakeSession>({
    createSession: () => {
      createStarted.resolve();
      return created.promise;
    },
    bindSession: async () => { bindCalls += 1; },
    readStats: async () => {
      readCalls += 1;
      return "{}";
    },
    disposeSession: async (session) => {
      disposeCalls += 1;
      disposed = session;
    },
    emit: (event) => emitted.push(event),
  });
  const run = lifecycle.run();
  await createStarted.promise;
  let runSettled = false, cancelSettled = false;
  void run.then(() => { runSettled = true; });
  const cancel = lifecycle.cancel();
  void cancel.then(() => { cancelSettled = true; });
  await flushMicrotasks();
  assert.strictEqual(runSettled, false, "run must wait for non-abortable creation");
  assert.strictEqual(cancelSettled, false, "cancel must wait for non-abortable creation");
  const session = { id: "non-abortable" };
  created.resolve(session);
  await Promise.all([run, cancel]);
  assert.strictEqual(bindCalls, 0);
  assert.strictEqual(readCalls, 0);
  assert.strictEqual(disposeCalls, 1);
  assert.strictEqual(disposed, session);
  assert.deepStrictEqual(emitted, []);
}
async function dropsLateStatsResultAfterCancellation(): Promise<void> {
  const readStarted = deferred<void>();
  const readResult = deferred<string>();
  const emitted: CapturedEvent[] = [];
  let disposeCalls = 0;
  let disposed: FakeSession | undefined;
  const session = { id: "late-stats" };
  const lifecycle = createGetSessionStatsRequestLifecycle<FakeSession>({
    createSession: async () => session,
    bindSession: async () => {},
    readStats: () => {
      readStarted.resolve();
      return readResult.promise;
    },
    disposeSession: async (target) => {
      disposeCalls += 1;
      disposed = target;
    },
    emit: (event) => emitted.push(event),
  });
  const run = lifecycle.run();
  await readStarted.promise;
  const cancel = lifecycle.cancel();
  readResult.resolve('{"session_id":"late"}');
  await Promise.all([run, cancel]);
  assert.deepStrictEqual(emitted, []);
  assert.strictEqual(disposeCalls, 1);
  assert.strictEqual(disposed, session);
}
async function readsStatsOnDemandWithoutCache(): Promise<void> {
  const emitted: CapturedEvent[] = [];
  const created: FakeSession[] = [], disposed: FakeSession[] = [];
  let readCalls = 0, sequence = 0;
  const deps = {
    createSession: async (): Promise<FakeSession> => {
      const session = { id: `session-${created.length + 1}` };
      created.push(session);
      return session;
    },
    bindSession: async (): Promise<void> => {},
    readStats: async (): Promise<string> => {
      readCalls += 1;
      sequence += 1;
      return JSON.stringify({ session_id: `read-${sequence}` });
    },
    disposeSession: async (session: FakeSession): Promise<void> => { disposed.push(session); },
    emit: (event: CapturedEvent): void => { emitted.push(event); },
  };
  const first = createGetSessionStatsRequestLifecycle(deps);
  await first.run();
  const second = createGetSessionStatsRequestLifecycle(deps);
  await second.run();
  assert.strictEqual(created.length, 2);
  assert.strictEqual(readCalls, 2);
  assert.strictEqual(emitted.length, 2);
  assert.strictEqual(emitted[0].event, "result");
  assert.strictEqual(emitted[1].event, "result");
  assert.strictEqual(emitted[0].content, '{"session_id":"read-1"}');
  assert.strictEqual(emitted[1].content, '{"session_id":"read-2"}');
  assert.notStrictEqual(emitted[0].content, emitted[1].content);
  assert.deepStrictEqual(disposed, created);
}
async function emitsSingleErrorTerminalOnStatsFailure(): Promise<void> {
  for (const stage of ["create", "bind", "read"] as const) {
    const emitted: CapturedEvent[] = [], disposed: FakeSession[] = [];
    let createCalls = 0;
    const failure = new Error(`${stage} failed`);
    const session = { id: `failure-${stage}` };
    const lifecycle = createGetSessionStatsRequestLifecycle<FakeSession>({
      createSession: async () => {
        createCalls += 1;
        if (stage === "create") throw failure;
        return session;
      },
      bindSession: async () => { if (stage === "bind") throw failure; },
      readStats: async () => {
        if (stage === "read") throw failure;
        return '{"session_id":"unexpected"}';
      },
      disposeSession: async (target) => { disposed.push(target); },
      emit: (event) => emitted.push(event),
    });
    await lifecycle.run();
    assert.strictEqual(emitted.length, 1, `${stage}: terminal count`);
    assert.strictEqual(emitted[0].event, "error", `${stage}: terminal kind`);
    assert.match(String(emitted[0].message), new RegExp(`${stage} failed`), `${stage}: message`);
    assert.strictEqual(createCalls, 1, `${stage}: creation runs per request`);
    if (stage === "create") assert.strictEqual(disposed.length, 0, "create failure has no session to dispose");
    else assert.deepStrictEqual(disposed, [session], `${stage}: temporary session disposed once`);
  }
}
async function acksStatsCancelBeforeBlockedCreationSettles(): Promise<void> {
  const created = deferred<FakeSession>();
  const createStarted = deferred<void>();
  const emitted: CapturedEvent[] = [];
  let disposeCalls = 0;
  const lifecycle = createGetSessionStatsRequestLifecycle<FakeSession>({
    createSession: () => { createStarted.resolve(); return created.promise; },
    bindSession: async () => {},
    readStats: async () => "{}",
    disposeSession: async () => { disposeCalls += 1; },
    emit: (event) => emitted.push(event),
    requestId: "stats-ack",
  });
  const registration = registerGetSessionStatsRequest("stats-ack", lifecycle);
  const run = lifecycle.run();
  await createStarted.promise;
  let ackResult: boolean | undefined;
  void cancelActiveBridgeRequest("stats-ack", "request canceled").then((canceled) => { ackResult = canceled; });
  await flushMicrotasks();
  assert.strictEqual(ackResult, true, "cancel ack must not await blocked creation");
  assert.strictEqual(lifecycle.isCanceled(), true, "cancel signal must be synchronous");
  assert.strictEqual(disposeCalls, 0);
  assert.deepStrictEqual(emitted, []);
  created.resolve({ id: "blocked" });
  await Promise.all([run, lifecycle.cancel()]);
  registration.release();
  assert.strictEqual(disposeCalls, 1);
  assert.deepStrictEqual(emitted, []);
}
async function reusesStatsRequestIdAfterImmediateCancel(): Promise<void> {
  const oldCreated = deferred<FakeSession>();
  const oldStarted = deferred<void>();
  const oldLifecycle = createGetSessionStatsRequestLifecycle<FakeSession>({
    createSession: () => { oldStarted.resolve(); return oldCreated.promise; },
    bindSession: async () => {},
    readStats: async () => "{}",
    disposeSession: async () => {},
    emit: () => {},
  });
  const oldRegistration = registerGetSessionStatsRequest("reused-stats", oldLifecycle);
  const oldRun = oldLifecycle.run();
  await oldStarted.promise;
  await cancelActiveBridgeRequest("reused-stats", "request canceled");
  const successorEmitted: CapturedEvent[] = [];
  const successorLifecycle = createGetSessionStatsRequestLifecycle<FakeSession>({
    createSession: async () => ({ id: "successor" }),
    bindSession: async () => {},
    readStats: async () => '{"session_id":"successor"}',
    disposeSession: async () => {},
    emit: (event) => successorEmitted.push(event),
  });
  const successorRegistration = registerGetSessionStatsRequest("reused-stats", successorLifecycle);
  await successorLifecycle.run();
  assert.strictEqual(successorEmitted.length, 1);
  assert.strictEqual(successorEmitted[0].event, "result");
  oldCreated.resolve({ id: "old" });
  await oldRun;
  oldRegistration.release();
  const canceledSuccessor = await cancelActiveBridgeRequest("reused-stats", "cancel successor");
  assert.strictEqual(canceledSuccessor, true, "predecessor cleanup must not remove successor");
  assert.strictEqual(successorLifecycle.isCanceled(), true);
  successorRegistration.release();
}
async function logsStatsFailuresWithRequestId(): Promise<void> {
  const originalWrite = process.stderr.write;
  const captured: string[] = [];
  process.stderr.write = ((chunk: string | Uint8Array): boolean => {
    captured.push(String(chunk));
    return true;
  }) as typeof process.stderr.write;
  const secret = "sk-abcdefghijklmnopqrstuvwx123456";
  try {
    const createLifecycle = createGetSessionStatsRequestLifecycle<FakeSession>({
      createSession: async () => { throw new Error(secret); },
      bindSession: async () => {},
      readStats: async () => "{}",
      disposeSession: async () => {},
      emit: () => {},
      requestId: "rid-create",
    });
    await createLifecycle.run();
    const disposeLifecycle = createGetSessionStatsRequestLifecycle<FakeSession>({
      createSession: async () => ({ id: "session" }),
      bindSession: async () => {},
      readStats: async () => { throw new Error("read failed"); },
      disposeSession: async () => { throw new Error(secret); },
      emit: () => {},
      requestId: "rid-dispose",
    });
    await disposeLifecycle.run();
  } finally {
    process.stderr.write = originalWrite;
  }
  const output = captured.join("");
  assert.match(output, /get-session-stats error: rid=rid-create/);
  assert.match(output, /get-session-stats dispose failed: rid=rid-dispose/);
  assert.ok(output.includes("[API_KEY_REDACTED]"));
  assert.ok(!output.includes(secret));
}
async function logsStatsFailureWithoutSessionPath(): Promise<void> {
  const originalWrite = process.stderr.write;
  const captured: string[] = [];
  process.stderr.write = ((chunk: string | Uint8Array): boolean => {
    captured.push(String(chunk));
    return true;
  }) as typeof process.stderr.write;
  const path = "/Users/alice/.aurelia/pi-agent/sessions/abc123.jsonl";
  const message = `session resume target is unavailable (absent): ${path}`;
  const emitted: CapturedEvent[] = [];
  try {
    const lifecycle = createGetSessionStatsRequestLifecycle<FakeSession>({
      createSession: async () => ({ id: "session" }),
      bindSession: async () => {},
      readStats: async () => { throw new Error(message); },
      disposeSession: async () => {},
      emit: (event) => { emitted.push(event as CapturedEvent); },
      requestId: "rid-path",
    });
    await lifecycle.run();
  } finally {
    process.stderr.write = originalWrite;
  }
  const output = captured.join("");
  assert.match(output, /get-session-stats error: rid=rid-path/);
  assert.ok(output.includes("abc123.jsonl"));
  assert.ok(!output.includes("/Users/alice"));
  assert.equal(emitted.length, 1);
  assert.equal(emitted[0].message, redactSDKError(message));
}

const SESSION_PATH_LOG_CASES: Array<{ name: string; message: string; wantIn: string[]; wantOut: string[] }> = [
  { name: "quoted path with spaces", message: "open '/Users/Igor Maneschy/.aurelia/x.jsonl' failed", wantIn: ["'x.jsonl'"], wantOut: ["Maneschy", "Igor"] },
  { name: "several paths", message: "a /Users/x/one.jsonl and /Users/y/two.jsonl", wantIn: ["one.jsonl", "two.jsonl"], wantOut: ["/Users"] },
  { name: "relative path", message: "resume sessions/abc.jsonl gone", wantIn: ["abc.jsonl"], wantOut: ["sessions/"] },
  { name: "message without a path is unchanged", message: "session 019dd-uuid not found", wantIn: ["session 019dd-uuid not found"], wantOut: [] },
  { name: "apostrophe in prose is not a quote", message: "can't open /a/b.jsonl", wantIn: ["can't open b.jsonl"], wantOut: ["/a/"] },
  { name: "credential glued to an unquoted path", message: "token sk-abcdefghijklmnopqrstuvwx/Users/a/s.jsonl", wantIn: ["s.jsonl"], wantOut: ["/Users", "sk-abcdef"] },
  { name: "credential glued to a quoted path", message: "token sk-abcdefghijklmnopqrstuvwx '/Users/a b/s.jsonl'", wantIn: ["'s.jsonl'"], wantOut: ["sk-abcdef", "a b", "/Users"] },
  { name: "mixed apostrophe in a double-quoted path with spaces", message: `open "/x/it's b/s.jsonl" failed`, wantIn: [`"s.jsonl"`], wantOut: ["/x/", "it's b"] },
  { name: "apostrophe inside a double-quoted name", message: `open "/x/it's.jsonl" failed`, wantIn: [`"it's.jsonl"`], wantOut: ["/x/"] },
  { name: "apostrophe in prose before a double-quoted path", message: `can't open "/a/b.jsonl" now`, wantIn: [`can't open "b.jsonl" now`], wantOut: ["/a/"] },];

async function captureStatsFailure(message: string): Promise<{ output: string; emitted: CapturedEvent[] }> {
  const originalWrite = process.stderr.write;
  const captured: string[] = [];
  process.stderr.write = ((chunk: string | Uint8Array): boolean => {
    captured.push(String(chunk));
    return true;
  }) as typeof process.stderr.write;
  const emitted: CapturedEvent[] = [];
  try {
    const lifecycle = createGetSessionStatsRequestLifecycle<FakeSession>({
      createSession: async () => ({ id: "session" }),
      bindSession: async () => {},
      readStats: async () => { throw new Error(message); },
      disposeSession: async () => {},
      emit: (event) => { emitted.push(event as CapturedEvent); },
      requestId: "rid-table",
    });
    await lifecycle.run();
  } finally {
    process.stderr.write = originalWrite;
  }
  return { output: captured.join(""), emitted };
}

async function logsSessionPathsAsBaseNames(): Promise<void> {
  for (const c of SESSION_PATH_LOG_CASES) {
    const { output, emitted } = await captureStatsFailure(c.message);
    for (const want of c.wantIn) assert.ok(output.includes(want), `${c.name}: log lacks ${want}: ${output}`);
    for (const bad of c.wantOut) assert.ok(!output.includes(bad), `${c.name}: log keeps ${bad}`);
    assert.equal(emitted.length, 1, `${c.name}: expected one event`);
    assert.equal(emitted[0].message, redactSDKError(c.message), `${c.name}: event changed`);
  }
}
function registerStatsLifecycleCases(): void {
  it("cancels stats before creation starts without create, publish, or terminal", cancelsStatsBeforeCreationStarts);
  it("keeps the session_resume_missing code on a stats failure", keepsResumeMissingCodeOnStatsFailure);
  it("emits no structured code for a generic stats failure", genericStatsFailureCarriesNoStructuredCode);
  it("classifies stats open failures by cause: I/O errno has no resume code", classifiesStatsOpenFailureByCause);
  it("real SDK rejects non-session content as missing and leaves the file unchanged", realSdkRejectsNonSessionContentAsMissing);
  it("cancels stats during non-abortable creation without new work and disposes session", cancelsStatsDuringNonAbortableCreation);
  it("drops late stats result after cancellation without terminal", dropsLateStatsResultAfterCancellation);
  it("reads stats on demand without cache and disposes temporary session", readsStatsOnDemandWithoutCache);
  it("emits single error terminal and disposes temporary session on stats failure", emitsSingleErrorTerminalOnStatsFailure);
  it("acks stats cancel before blocked creation settles without terminal", acksStatsCancelBeforeBlockedCreationSettles);
  it("reuses stats request id after cancel without deleting successor handle", reusesStatsRequestIdAfterImmediateCancel);
  it("logs stats errors and dispose failures with request id and redaction", logsStatsFailuresWithRequestId);
  it("reportFailure log contains no absolute session path and the event is unchanged", logsStatsFailureWithoutSessionPath);
  it("reportFailure log reduces session paths to base names in every case, event unchanged", logsSessionPathsAsBaseNames);
}
describe("get-session-stats request lifecycle", registerStatsLifecycleCases);
type PiSessionSerializer = ReturnType<typeof createPiSessionSerializer>;
interface SerializerProbe { active: number; maxActive: number; events: string[]; }
async function keepsResumeMissingCodeOnStatsFailure(): Promise<void> {
  const emitted: CapturedEvent[] = [];
  const lifecycle = createGetSessionStatsRequestLifecycle<FakeSession>({
    createSession: async () => {
      throw new SessionResumeMissingError("/tmp/gone.jsonl", "not found");
    },
    bindSession: async () => {},
    readStats: async () => "{}",
    disposeSession: async () => {},
    emit: (event) => emitted.push(event),
  });
  await lifecycle.run();
  assert.strictEqual(emitted.length, 1);
  assert.strictEqual(emitted[0].event, "error");
  assert.strictEqual(emitted[0].code, SESSION_RESUME_MISSING);
  assert.match(String(emitted[0].message), /session resume target is unavailable/);
}
async function classifiesStatsOpenFailureByCause(): Promise<void> {
  const file = "/sessions/s.jsonl";
  const errnoError = (code: string, message: string): Error => Object.assign(new Error(message), { code });
  const cases: Array<{ name: string; cause: unknown; wantCode: boolean }> = [
    { name: "not found", cause: undefined, wantCode: true },
    { name: "invalid session content (no errno)", cause: new SyntaxError("Unexpected token"), wantCode: true },
    { name: "ENOENT", cause: errnoError("ENOENT", "ENOENT: no such file"), wantCode: true },
    { name: "ENOTDIR", cause: errnoError("ENOTDIR", "ENOTDIR: not a directory"), wantCode: true },
    { name: "EIO", cause: errnoError("EIO", "EIO: i/o error"), wantCode: false },
    { name: "EACCES", cause: errnoError("EACCES", "EACCES: permission denied"), wantCode: false },
  ];
  for (const c of cases) {
    const emitted: CapturedEvent[] = [];
    const lifecycle = createGetSessionStatsRequestLifecycle<FakeSession>({
      createSession: async () => {
        throw new SessionResumeMissingError(file, c.name, { cause: c.cause });
      },
      bindSession: async () => {},
      readStats: async () => "{}",
      disposeSession: async () => {},
      emit: (event) => emitted.push(event),
    });
    await lifecycle.run();
    assert.strictEqual(emitted.length, 1, c.name);
    assert.strictEqual(emitted[0].event, "error", c.name);
    if (c.wantCode) assert.strictEqual(emitted[0].code, SESSION_RESUME_MISSING, c.name);
    else assert.strictEqual("code" in emitted[0], false, c.name);
  }
}
// Real SDK: a non-empty file that is not a pi session makes SessionManager.open
// throw a plain Error. The stats path must classify it missing and leave the
// file untouched. HOME and the agent dir point at a temp directory.
async function realSdkRejectsNonSessionContentAsMissing(): Promise<void> {
  const home = mkdtempSync(join(tmpdir(), "sess-home-"));
  const dir = mkdtempSync(join(tmpdir(), "sess-cwd-"));
  const file = join(dir, "not-a-session.jsonl");
  writeFileSync(file, "this is not a pi session\n");
  const before = readFileSync(file);
  const saved: Record<string, string | undefined> = { HOME: process.env.HOME, PI_CODING_AGENT_DIR: process.env.PI_CODING_AGENT_DIR };
  process.env.HOME = home;
  process.env.PI_CODING_AGENT_DIR = join(home, "agent");
  try {
    let caught: unknown;
    try {
      await resolveSessionManagerWith(productionSessionManagerDeps(), { resume: file, cwd: dir }, "");
    } catch (err: unknown) {
      caught = err;
    }
    assert.ok(caught instanceof SessionResumeMissingError);
    const cause = (caught as Error).cause as { code?: unknown } | undefined;
    assert.ok(cause instanceof Error);
    assert.strictEqual(cause.code, undefined);

    const emitted: CapturedEvent[] = [];
    const lifecycle = createGetSessionStatsRequestLifecycle<unknown>({
      createSession: () => resolveSessionManagerWith(productionSessionManagerDeps(), { resume: file, cwd: dir }, ""),
      bindSession: async () => {},
      readStats: async () => "{}",
      disposeSession: async () => {},
      emit: (event) => emitted.push(event),
    });
    await lifecycle.run();
    assert.strictEqual(emitted.length, 1);
    assert.strictEqual(emitted[0].code, SESSION_RESUME_MISSING);
    assert.deepStrictEqual(readFileSync(file), before);
  } finally {
    for (const [key, value] of Object.entries(saved)) {
      if (value === undefined) delete process.env[key];
      else process.env[key] = value;
    }
    rmSync(home, { recursive: true, force: true });
    rmSync(dir, { recursive: true, force: true });
  }
}
async function genericStatsFailureCarriesNoStructuredCode(): Promise<void> {
  const emitted: CapturedEvent[] = [];
  const lifecycle = createGetSessionStatsRequestLifecycle<FakeSession>({
    createSession: async () => {
      throw new Error("sdk exploded");
    },
    bindSession: async () => {},
    readStats: async () => "{}",
    disposeSession: async () => {},
    emit: (event) => emitted.push(event),
  });
  await lifecycle.run();
  assert.strictEqual(emitted.length, 1);
  assert.strictEqual(emitted[0].event, "error");
  assert.strictEqual("code" in emitted[0], false);
}
async function failFirstSerializedCreation(serialize: PiSessionSerializer, probe: SerializerProbe): Promise<void> {
  const failure = new Error("creation failed");
  const gate = deferred<void>();
  const started = deferred<void>();
  const first = serialize(async () => {
    probe.active += 1;
    probe.maxActive = Math.max(probe.maxActive, probe.active);
    probe.events.push("first:start");
    started.resolve();
    try {
      await gate.promise;
      throw failure;
    } finally {
      probe.active -= 1;
      probe.events.push("first:end");
    }
  });
  await started.promise;
  assert.deepStrictEqual(probe.events, ["first:start"]);
  gate.resolve();
  await assert.rejects(first, failure);
  await flushMicrotasks();
  assert.deepStrictEqual(probe.events, ["first:start", "first:end"]);
}
async function serializeConcurrentQueryAndStats(serialize: PiSessionSerializer, probe: SerializerProbe): Promise<void> {
  const queryGate = deferred<void>();
  const queryStarted = deferred<void>();
  const query = serialize(async () => {
    probe.active += 1;
    probe.maxActive = Math.max(probe.maxActive, probe.active);
    probe.events.push("query:start");
    queryStarted.resolve();
    try {
      await queryGate.promise;
      return "query-result";
    } finally {
      probe.active -= 1;
      probe.events.push("query:end");
    }
  });
  const stats = serialize(async () => {
    probe.active += 1;
    probe.maxActive = Math.max(probe.maxActive, probe.active);
    probe.events.push("stats:start");
    try {
      return "stats-result";
    } finally {
      probe.active -= 1;
      probe.events.push("stats:end");
    }
  });
  await queryStarted.promise;
  await flushMicrotasks();
  assert.strictEqual(probe.events.includes("stats:start"), false, "stats must wait for active query creation");
  queryGate.resolve();
  const [queryValue, statsValue] = await Promise.all([query, stats]);
  assert.strictEqual(queryValue, "query-result");
  assert.strictEqual(statsValue, "stats-result");
}
async function releasesSerializerAfterFailureAndSerializesConcurrentCreations(): Promise<void> {
  const serialize = createPiSessionSerializer();
  const probe: SerializerProbe = { active: 0, maxActive: 0, events: [] };
  await failFirstSerializedCreation(serialize, probe);
  await serializeConcurrentQueryAndStats(serialize, probe);
  assert.strictEqual(probe.maxActive, 1);
  assert.deepStrictEqual(probe.events, [
    "first:start", "first:end", "query:start", "query:end", "stats:start", "stats:end",
  ]);
}
async function keepsCreationSerializerLockedAfterCancellation(): Promise<void> {
  const serialize = createPiSessionSerializer();
  const firstGate = deferred<FakeSession>();
  const createStarted = deferred<void>();
  const emitted: CapturedEvent[] = [], events: string[] = [];
  const firstSession = { id: "first" };
  let active = 0, maxActive = 0, bindCalls = 0, readCalls = 0, disposeCalls = 0;
  let disposed: FakeSession | undefined;
  const lifecycle = createGetSessionStatsRequestLifecycle<FakeSession>({
    createSession: () =>
      serialize(async () => {
        active += 1;
        maxActive = Math.max(maxActive, active);
        events.push("stats:create:start");
        createStarted.resolve();
        try { return await firstGate.promise; }
        finally {
          active -= 1;
          events.push("stats:create:end");
        }
      }),
    bindSession: async () => { bindCalls += 1; },
    readStats: async () => { readCalls += 1; return "{}"; },
    disposeSession: async (session) => {
      disposeCalls += 1;
      disposed = session;
      events.push("stats:dispose");
    },
    emit: (event) => emitted.push(event),
  });
  const run = lifecycle.run();
  await createStarted.promise;
  const cancel = lifecycle.cancel();
  const nextStarted = deferred<void>();
  const next = serialize(async () => {
    active += 1;
    maxActive = Math.max(maxActive, active);
    events.push("next:create:start");
    nextStarted.resolve();
    try { return { id: "next" }; }
    finally {
      active -= 1;
      events.push("next:create:end");
    }
  });
  await flushMicrotasks();
  assert.strictEqual(events.includes("next:create:start"), false, "next creation must wait");
  assert.strictEqual(maxActive, 1);
  firstGate.resolve(firstSession);
  await Promise.all([run, cancel, next]);
  assert.strictEqual(maxActive, 1);
  assert.strictEqual(bindCalls, 0);
  assert.strictEqual(readCalls, 0);
  assert.strictEqual(disposeCalls, 1);
  assert.strictEqual(disposed, firstSession);
  assert.deepStrictEqual(emitted, []);
  assert.ok(events.indexOf("next:create:start") > events.indexOf("stats:create:end"));
}
async function skipsQueuedStatsCreationAfterCancel(): Promise<void> {
  const serialize = createPiSessionSerializer();
  const queryGate = deferred<void>();
  const queryStarted = deferred<void>();
  const probe: SerializerProbe = { active: 0, maxActive: 0, events: [] };
  const query = serialize(async () => {
    probe.active += 1;
    probe.maxActive = Math.max(probe.maxActive, probe.active);
    probe.events.push("query:start");
    queryStarted.resolve();
    try {
      await queryGate.promise;
      return "query";
    } finally {
      probe.active -= 1;
      probe.events.push("query:end");
    }
  });
  await queryStarted.promise;
  const enqueued = deferred<void>();
  const emitted: CapturedEvent[] = [];
  let innerCalls = 0;
  let lifecycle: GetSessionStatsRequestLifecycle | undefined;
  const isCanceled = (): boolean => lifecycle?.isCanceled() ?? false;
  lifecycle = createGetSessionStatsRequestLifecycle<FakeSession>({
    createSession: () => {
      enqueued.resolve();
      return serialize(async () => {
        innerCalls += 1;
        probe.events.push("stats:inner");
        return { id: "stats" };
      }, isCanceled);
    },
    bindSession: async () => {},
    readStats: async () => "{}",
    disposeSession: async () => {},
    emit: (event) => emitted.push(event),
  });
  const registration = registerGetSessionStatsRequest("queued-stats", lifecycle);
  const run = lifecycle.run();
  await enqueued.promise;
  const next = serialize(async () => {
    probe.events.push("next:create");
    return "next";
  });
  await cancelActiveBridgeRequest("queued-stats", "request canceled");
  queryGate.resolve();
  const [, , nextValue] = await Promise.all([query, run, next]);
  await lifecycle.cancel();
  registration.release();
  assert.strictEqual(innerCalls, 0, "canceled queued stats must not start createPiSessionInner");
  assert.strictEqual(nextValue, "next");
  assert.strictEqual(probe.maxActive, 1);
  assert.deepStrictEqual(emitted, []);
  assert.deepStrictEqual(probe.events, ["query:start", "query:end", "next:create"]);
}
async function keepsReusedStreamBudgetOwnedBySuccessor(): Promise<void> {
  const budget = new StdoutEmissionBudget(2);
  const firstOwner = budget.begin("reused-stream");
  assert.ok(firstOwner);
  const successorOwner = budget.begin("reused-stream");
  assert.ok(successorOwner);
  budget.finishOwned("reused-stream", firstOwner);
  assert.strictEqual(budget.activeStreamCount(), 1);
  budget.finishOwned("reused-stream", successorOwner);
  assert.strictEqual(budget.activeStreamCount(), 0);
}
function registerSerializerCases(): void {
  it("releases creation serializer after failure and serializes concurrent query and stats creations without overlap", releasesSerializerAfterFailureAndSerializesConcurrentCreations);
  it("keeps creation serializer locked until non-abortable creation settles after cancellation", keepsCreationSerializerLockedAfterCancellation);
  it("does not start queued stats creation after cancel and drains serializer queue", skipsQueuedStatsCreationAfterCancel);
  it("keeps reused stream budget owned by successor", keepsReusedStreamBudgetOwnedBySuccessor);
}
describe("PI session creation serializer", registerSerializerCases);

// Session file paths in bridge log lines: only the file name may reach stderr.
function captureStderrSync(run: () => void): string {
  const original = process.stderr.write;
  let out = "";
  process.stderr.write = ((chunk: string | Uint8Array): boolean => {
    out += String(chunk);
    return true;
  }) as typeof process.stderr.write;
  try {
    run();
  } finally {
    process.stderr.write = original;
  }
  return out;
}

describe("session paths in bridge log lines", () => {
  it("the production log sink keeps only the session file name of raw SDK errors", () => {
    const line = captureStderrSync(() => productionSessionManagerDeps().log?.(
      "get-session-stats error: rid=r1 ENOENT: open '/private/agent-home/sessions/abc.jsonl'",
    ));
    assert.match(line, /abc\.jsonl/);
    assert.doesNotMatch(line, /private\/agent-home/);
  });

  it("an unmatched implicit resume logs only the session file name", async () => {
    const deps = {
      ...productionSessionManagerDeps(),
      existsSync: () => false,
      listAll: async () => [],
      create: (): never => {
        throw new Error("create stubbed in test");
      },
    };
    let line = "";
    const original = process.stderr.write;
    process.stderr.write = ((chunk: string | Uint8Array): boolean => {
      line += String(chunk);
      return true;
    }) as typeof process.stderr.write;
    try {
      await resolveSessionManagerWith(deps, { continue: true, cwd: "/tmp" }, "/private/agent-home/sessions/abc.jsonl")
        .catch(() => undefined);
    } finally {
      process.stderr.write = original;
    }
    assert.match(line, /session not found for resume=abc\.jsonl/);
    assert.doesNotMatch(line, /private\/agent-home/);
  });
});

// The sink reduces session paths to file names. Each case is the exact message after the
// "[bridge] " prefix.
describe("session file names in the bridge log sink", () => {
  const cases: Array<[string, string]> = [
    ["resume=/d/x.jsonl", "resume=x.jsonl"],
    ["file=/d/x.jsonl", "file=x.jsonl"],
    ["/home/a=b/s/x.jsonl", "x.jsonl"],
    ["resume=/home/a=b/s/x.jsonl", "resume=x.jsonl"],
    ["resume=none", "resume=none"],
    ['load "/home/my dir/s/x.jsonl" now', 'load "x.jsonl" now'],
  ];
  for (const [input, expected] of cases) {
    it(`logs ${JSON.stringify(input)} as ${JSON.stringify(expected)}`, () => {
      const line = captureStderrSync(() => productionSessionManagerDeps().log?.(input));
      assert.equal(line.slice(line.indexOf("[bridge] ") + "[bridge] ".length).trimEnd(), expected);
    });
  }

  it("keeps only the file name of a session path at the start of a 1 MB line, and stays bounded", () => {
    const hostile = "/private/agent-home/sessions/x.jsonl " + "word a=b/c ".repeat(100_000);
    const line = captureStderrSync(() => productionSessionManagerDeps().log?.(hostile));
    const message = line.slice(line.indexOf("[bridge] ") + "[bridge] ".length).trimEnd();
    assert.ok(message.startsWith("x.jsonl word a=b/c"), "file name must lead the logged message");
    assert.doesNotMatch(message, /private\/agent-home/);
    assert.ok(message.length <= 2048, "message is " + message.length + " characters, over the bridge cap");
  });

  it("leaves a long token of path separators unchanged", () => {
    const long = "/a".repeat(200_000);
    const line = captureStderrSync(() => productionSessionManagerDeps().log?.(long));
    const message = line.slice(line.indexOf("[bridge] ") + "[bridge] ".length).trimEnd();
    assert.ok(message.length >= 1000 && message.length <= 2048, "message is " + message.length + " characters");
    assert.equal(message, long.slice(0, message.length), "logged message must be an unchanged prefix of the input");
  });
});

describe("query start log line", () => {
  it("names only the resume file, through the injected production sink", () => {
    // Only the five deps createQueryRequest calls are stubbed; log is the production sink,
    // the same function index.ts injects into the query runtime.
    const deps = {
      log: productionSessionManagerDeps().log,
      chatKey: () => "chat-key",
      emit: () => undefined,
      createRequestLifecycle: () => ({}),
      createToolDurationTracker: () => ({}),
    } as unknown as Parameters<typeof createQueryRequest>[1];
    const req = {
      request_id: "r1",
      options: { resume: "/private/agent-home/sessions/abc.jsonl" },
    } as unknown as Parameters<typeof createQueryRequest>[0];
    const line = captureStderrSync(() => {
      createQueryRequest(req, deps);
    });
    assert.match(line, /query start — rid=r1 .*resume=abc\.jsonl/);
    assert.doesNotMatch(line, /private\/agent-home/);
  });
});
