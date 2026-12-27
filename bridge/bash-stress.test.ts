import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { DEFAULT_SENSITIVE_PATTERNS, evaluateToolPolicy, type SecurityContext } from "./index.ts";

// A command of about 100 KB that mixes plain text, unbalanced quotes, many $( and
// backticks, and a long rm argument. The bound is generous; the point is that the
// lexer and rules stay roughly linear.
const CLI = "/usr/local/bin/aurelia";
const ctx: SecurityContext = { enabled: true, profile: "execute_safe", mode: "block", cwd: "/work/project", sensitive_paths: DEFAULT_SENSITIVE_PATTERNS, allowed_outside_cwd: [] };

function hostileCommand(): string {
  const plain = "echo " + "word ".repeat(5000);
  const quotes = ' "it\'s unbalanced '.repeat(2000);
  const substitutions = ' "$(x'.repeat(4000);
  const ticks = ' "`y'.repeat(4000);
  const longRm = "; rm -rf /tmp/" + "a/".repeat(2000);
  return plain + quotes + substitutions + ticks + longRm;
}

describe("very long Bash commands finish quickly", () => {
  it("decides a 100 KB hostile command well under the bound", () => {
    const command = hostileCommand();
    assert.ok(command.length >= 90_000, `command is ${command.length} characters`);
    const started = performance.now();
    const decision = evaluateToolPolicy("bash", { command }, ctx, CLI, false);
    const elapsed = performance.now() - started;
    assert.ok(decision.decision, "a decision is returned");
    assert.ok(elapsed < 15000, `took ${Math.round(elapsed)} ms, bound 15000 ms`);
  });
});
describe("other long shapes finish quickly", () => {
  for (const [name, command] of [
    ["a 100 KB command of plain words", "echo " + "word ".repeat(20000)],
    ["a 100 KB command of repeated chmod words", "chmod x ".repeat(12500)],
    ["a 100 KB command of repeated chown words", "chown x ".repeat(12500)],
  ] as const) {
    it(`decides ${name} well under the bound`, () => {
      assert.ok(command.length >= 90_000, `command is ${command.length} characters`);
      const started = performance.now();
      evaluateToolPolicy("bash", { command }, ctx, CLI, false);
      const elapsed = performance.now() - started;
      assert.ok(elapsed < 15000, `took ${Math.round(elapsed)} ms, bound 15000 ms`);
    });
  }
});
