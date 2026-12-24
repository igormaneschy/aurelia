import { describe, it } from "node:test";
import assert from "node:assert";
import { publishQuerySession } from "./query-session.ts";
import type { PreparedQuerySession, QueryChatOptions, QuerySessionContext } from "./query-session.ts";
import type { ChatSessionState, PiAgentSession, SecurityContext } from "./index.ts";

// Partial fake: publishQuerySession reads only these members, so the rest of
// QuerySessionContext is left out on purpose.
function fakeContext(options: QueryChatOptions) {
  const hookCalls: unknown[][] = [];
  const partial = {
    reqId: "req-1",
    chatKey: "100:0",
    options,
    sessionOwner: Symbol("owner"),
    log: () => {},
    isRequestCanceled: () => false,
    ownsChat: () => true,
    deleteChatOwner: () => {},
    hasChatSession: () => false,
    registerChatSession: (_state: ChatSessionState) => true,
    installSecurityHook: (...args: unknown[]) => {
      hookCalls.push(args);
      return () => {};
    },
  };
  return { ctx: partial as unknown as QuerySessionContext, hookCalls };
}

const security: SecurityContext = { enabled: true, profile: "execute_safe", mode: "block", cwd: "/work" };
const prepared: PreparedQuerySession = {
  session: { sessionId: "s-1", sessionFile: undefined } as unknown as PiAgentSession,
  sessionId: "s-1",
};

describe("publishQuerySession hands the granted CLI path to the security hook", () => {
  it("passes options.cron_cli_path as the hook's third argument", async () => {
    const { ctx, hookCalls } = fakeContext({ security, cron_cli_path: "/usr/local/bin/aurelia" });
    await publishQuerySession(ctx, prepared, () => {});
    assert.equal(hookCalls.length, 1);
    assert.equal(hookCalls[0][2], "/usr/local/bin/aurelia");
  });

  it("passes no path when the request grants none", async () => {
    const { ctx, hookCalls } = fakeContext({ security });
    await publishQuerySession(ctx, prepared, () => {});
    assert.equal(hookCalls[0][2], undefined);
  });
});