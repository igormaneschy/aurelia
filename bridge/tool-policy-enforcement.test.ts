import { after, describe, it } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createBashTool, createReadTool } from "@earendil-works/pi-coding-agent";
import { runToolCall } from "@earendil-works/pi-agent-core";
import type { AssistantMessage } from "@earendil-works/pi-ai";
import { DEFAULT_SENSITIVE_PATTERNS, installSecurityHook, type AuditEntry, type SecurityContext } from "./index.ts";

// Real SDK tool definitions run through the SDK's per-call path (runToolCall:
// validation, beforeToolCall, execute), with the real Aurelia hook installed.
// No model, no network, no credentials. Dummy files live in a temp root that is
// removed afterwards; audit entries are collected in memory, never written to disk.

const root = mkdtempSync(join(tmpdir(), "policy-e2e-"));
const cwd = join(root, "project");
const outside = join(root, "outside.txt");
mkdirSync(cwd);
writeFileSync(join(cwd, ".env"), "SECRET=dummy\n");
writeFileSync(outside, "outside-data\n");
after(() => rmSync(root, { recursive: true, force: true }));

const tools = [createReadTool(cwd), createBashTool(cwd)];
const assistantMessage = {} as unknown as AssistantMessage;

function security(overrides: Partial<SecurityContext> = {}): SecurityContext {
  return {
    enabled: true,
    profile: "execute_safe",
    mode: "block",
    cwd,
    sensitive_paths: DEFAULT_SENSITIVE_PATTERNS,
    allowed_outside_cwd: [],
    ...overrides,
  };
}

function hookFor(sec: SecurityContext, softEnforced: boolean) {
  const entries: AuditEntry[] = [];
  const agent = { beforeToolCall: async () => undefined };
  installSecurityHook(agent, sec, (e) => entries.push(e), undefined, softEnforced);
  return { hook: agent.beforeToolCall, entries };
}

async function call(name: string, args: Record<string, unknown>, hook: ReturnType<typeof hookFor>["hook"]) {
  return runToolCall(
    { type: "toolCall", id: `t-${name}`, name, arguments: args } as never,
    { tools, assistantMessage, context: { messages: [], tools: [] } as never, beforeToolCall: hook } as never,
  );
}

describe("real SDK tools through the real hook", () => {
  it("blocks a lowercase read of the dummy .env in both stages", async () => {
    for (const enforce of [false, true]) {
      const { hook, entries } = hookFor(security(), enforce);
      const out = await call("read", { path: join(cwd, ".env") }, hook);
      assert.equal(out.isError, true, `enforce=${enforce}`);
      assert.equal(entries.at(-1)?.decision, "block");
      assert.equal(entries.at(-1)?.rule, "sensitive_path");
    }
  });

  it("allows a read outside cwd in stage 1 and records it, and blocks it with the flag on", async () => {
    const recorded = hookFor(security(), false);
    const allowed = await call("read", { path: outside }, recorded.hook);
    assert.equal(allowed.isError, false);
    assert.equal(recorded.entries.at(-1)?.decision, "would_block");
    assert.equal(recorded.entries.at(-1)?.rule, "outside_cwd");

    const enforced = hookFor(security(), true);
    const blocked = await call("read", { path: outside }, enforced.hook);
    assert.equal(blocked.isError, true);
  });

  it("runs whoami in stage 1 and blocks it with the flag on", async () => {
    const recorded = hookFor(security(), false);
    const allowed = await call("bash", { command: "whoami" }, recorded.hook);
    assert.equal(allowed.isError, false);
    assert.equal(recorded.entries.at(-1)?.rule, "bash_allowlist");

    const enforced = hookFor(security(), true);
    const blocked = await call("bash", { command: "whoami" }, enforced.hook);
    assert.equal(blocked.isError, true);
  });

  it("fails closed when the policy itself throws", async () => {
    const broken = security();
    Object.defineProperty(broken, "request_source", {
      get() {
        throw new Error("policy exploded");
      },
    });
    const { hook, entries } = hookFor(broken, false);
    const out = await call("read", { path: outside }, hook);
    assert.equal(out.isError, true);
    assert.equal(entries.at(-1)?.decision, "block");
  });
});
