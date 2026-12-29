import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { sessionToolAllowlist } from "./index.ts";

type Options = Parameters<typeof sessionToolAllowlist>[0];

const observeChat: Options = {
  cwd: "/work",
  security: { enabled: true, profile: "observe", mode: "block", cwd: "/work", request_source: "chat" },
};

describe("sessionToolAllowlist", () => {
  it("gives an enabled security context with no allowed tool an empty list, not SDK defaults", () => {
    assert.deepEqual(sessionToolAllowlist(observeChat), []);
  });

  it("keeps the list empty when a deny-only request has an enabled security context", () => {
    const denyOnly: Options = { ...observeChat, disallowed_tools: ["Read"] };
    assert.deepEqual(sessionToolAllowlist(denyOnly), []);
  });

  it("keeps the present behaviour for a request without a security context", () => {
    assert.equal(sessionToolAllowlist({ cwd: "/work" }), undefined);
  });

  it("keeps the granted tools and the utility tools when an allowed tool is present", () => {
    const granted: Options = { ...observeChat, allowed_tools: ["Read"] };
    const tools = sessionToolAllowlist(granted) ?? [];
    assert.ok(tools.includes("read"));
    assert.ok(tools.includes("mcp"));
  });

  it("still applies the denial to a utility tool", () => {
    const denied: Options = { ...observeChat, allowed_tools: ["Read"], disallowed_tools: ["mcp"] };
    assert.ok(!(sessionToolAllowlist(denied) ?? []).includes("mcp"));
  });
});
