import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { DEFAULT_SENSITIVE_PATTERNS, evaluateToolPolicy, type SecurityContext } from "./index.ts";

// Glob, LS and Grep on the sensitive directories themselves, not only on files inside them.
const CWD = "/work/project";
const ctx = {
  enabled: true,
  profile: "execute_safe",
  mode: "block",
  cwd: CWD,
  sensitive_paths: DEFAULT_SENSITIVE_PATTERNS,
  allowed_outside_cwd: [],
} as SecurityContext;
const DIRECTORIES = [".ssh", ".aurelia/config", ".notebooklm", ".pi"];

// evaluateToolPolicyEnforced judges one call in the enforce stage.
function evaluateToolPolicyEnforced(tool: string, args: Record<string, unknown>) {
  return evaluateToolPolicy(tool, args, ctx, undefined, true);
}

describe("search tools on sensitive directories", () => {
  for (const tool of ["Glob", "LS", "Grep"]) {
    for (const dir of DIRECTORIES) {
      it(`blocks ${tool} on the sensitive directory ${dir}`, () => {
        const r = evaluateToolPolicyEnforced(tool, { path: `${CWD}/${dir}`, pattern: "*" });
        assert.equal(r.decision, "block");
        assert.equal(r.rule, "sensitive_path");
      });
    }
  }
});

describe("empty and dot paths resolve to the working directory", () => {
  it("allows Glob with an empty path", () => {
    assert.equal(evaluateToolPolicyEnforced("Glob", { path: "", pattern: "*" }).decision, "allow");
  });
  it("allows LS with a dot path", () => {
    assert.equal(evaluateToolPolicyEnforced("LS", { path: "." }).decision, "allow");
  });
  it("allows Grep with a dot path", () => {
    assert.equal(evaluateToolPolicyEnforced("Grep", { path: ".", pattern: "TODO" }).decision, "allow");
  });
  it("allows Glob with no path", () => {
    assert.equal(evaluateToolPolicyEnforced("Glob", { pattern: "*" }).decision, "allow");
  });
});
