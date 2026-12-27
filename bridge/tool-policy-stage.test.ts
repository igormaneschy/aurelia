import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { hardDecision, softDecision, softEnforced } from "./tool-policy-stage.ts";

describe("soft rules by stage", () => {
  it("records a soft violation as would_block in the record stage", () => {
    const d = softDecision("bash_allowlist", "not on allowlist", false);
    assert.equal(d.decision, "would_block");
    assert.equal(d.rule, "bash_allowlist");
  });

  it("blocks a soft violation in the enforce stage", () => {
    const d = softDecision("bash_allowlist", "not on allowlist", true);
    assert.equal(d.decision, "block");
    assert.equal(d.rule, "bash_allowlist");
  });

  it("always blocks a hard violation with its rule code", () => {
    const d = hardDecision("sensitive_path", "read of credential path");
    assert.equal(d.decision, "block");
    assert.equal(d.rule, "sensitive_path");
  });

  it("enforces soft rules only in block mode with the flag on", () => {
    assert.equal(softEnforced("block", true), true);
    assert.equal(softEnforced("block", false), false);
    assert.equal(softEnforced("warn", true), false);
    assert.equal(softEnforced("", false), false);
  });
});
