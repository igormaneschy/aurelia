import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { sessionToolAllowlist } from "./index.ts";

// Produced by internal/pipeline/chat_tool_allowlist_test.go from the real buildBridgeRequest.
type ChatCase = {
  name: string;
  allowed_tools?: string[];
  disallowed_tools?: string[];
  profile: string;
  security_enabled: boolean;
};
const cases = JSON.parse(
  readFileSync(new URL("./testdata/chat-allowlists.json", import.meta.url), "utf8"),
) as ChatCase[];

describe("chat tool lists through sessionToolAllowlist", () => {
  for (const c of cases) {
    const opts: Parameters<typeof sessionToolAllowlist>[0] = {
      allowed_tools: c.allowed_tools,
      disallowed_tools: c.disallowed_tools,
      security: { enabled: c.security_enabled, profile: c.profile, mode: "block", cwd: "", request_source: "chat" },
    };
    if (c.name.startsWith("observe")) {
      it(`${c.name}: no tools, not SDK defaults`, () => {
        assert.deepEqual(sessionToolAllowlist(opts), []);
      });
    } else {
      it(`${c.name}: keeps mcp`, () => {
        assert.ok((sessionToolAllowlist(opts) ?? []).includes("mcp"), "ordinary chat must keep the mcp proxy");
      });
    }
  }
});
