import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { translateAllowedTools } from "./index.ts";

// Captured before the tool-policy change. The allowlist output feeds the cron
// approval fingerprint, so any difference here would invalidate stored approvals.
const golden: Record<string, string[] | undefined> = JSON.parse(
  readFileSync(fileURLToPath(new URL("./testdata/allowlist-golden.json", import.meta.url)), "utf8"),
);

const cases: Record<string, [string[] | undefined, string[] | undefined]> = {
  allowReadOnly: [["Read", "Grep", "Glob", "LS"], undefined],
  allowMixed: [["Bash", "Read", "Write", "Edit", "WebFetch", "Glob"], ["Bash"]],
  denyOnlyWebSearch: [undefined, ["WebSearch"]],
  denyAllBuiltins: [undefined, ["Read", "Write", "Edit", "Bash", "Grep", "Glob", "LS", "WebFetch", "WebSearch"]],
  allowEmpty: [[], undefined],
  unrestricted: [undefined, undefined],
  allowCronMCP: [["mcp", "Read"], undefined],
};

describe("allowlist output is unchanged by the policy change", () => {
  for (const [name, [allowed, disallowed]] of Object.entries(cases)) {
    it(`translateAllowedTools golden: ${name}`, () => {
      assert.deepEqual(translateAllowedTools(allowed, disallowed) ?? null, golden[name] ?? null);
    });
  }
});
