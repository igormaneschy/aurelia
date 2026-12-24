import { afterEach, beforeEach, describe, it } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, existsSync, readFileSync, realpathSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { DEFAULT_SENSITIVE_PATTERNS, installSecurityHook, type SecurityContext } from "./index.ts";

// HOME and AURELIA_HOME point at a temp folder, so no test writes the real ~/.aurelia.
let root = "";
let savedHome: string | undefined;
let savedAurelia: string | undefined;
let stateDir = "";

beforeEach(() => {
  savedHome = process.env.HOME;
  savedAurelia = process.env.AURELIA_HOME;
  root = mkdtempSync(join(tmpdir(), "aurelia-redact-"));
  stateDir = join(root, "state");
  process.env.HOME = root;
  process.env.AURELIA_HOME = stateDir;
});

afterEach(() => {
  process.env.HOME = savedHome ?? "";
  if (savedAurelia === undefined) delete process.env.AURELIA_HOME;
  else process.env.AURELIA_HOME = savedAurelia;
  rmSync(root, { recursive: true, force: true });
});

function securityFor(cwd: string): SecurityContext {
  return {
    enabled: true,
    profile: "execute_safe",
    mode: "block",
    cwd,
    sensitive_paths: DEFAULT_SENSITIVE_PATTERNS,
    allowed_outside_cwd: [],
    chat_id: 4242,
    agent_name: "pi",
  } as SecurityContext;
}

// readRead sends a Read of path through the hook and returns the hook's result.
async function readRead(cwd: string, path: string): Promise<unknown> {
  const agent = { beforeToolCall: async (..._args: unknown[]): Promise<unknown> => undefined };
  installSecurityHook(agent as never, securityFor(cwd), undefined, undefined, false);
  return agent.beforeToolCall({ toolCall: { name: "Read" }, args: { path } } as never, new AbortController().signal);
}

describe("home folder in audit entries", () => {
  it("writes the home folder as ~ in a hard entry, for a lexical home", async () => {
    await readRead(join(root, "project"), join(root, "project", "config.json"));
    const log = readFileSync(join(stateDir, "audit-enforcement.log"), "utf8");
    assert.doesNotMatch(log, new RegExp(root.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")));
    assert.match(log, /"cwd":"~\/project"/);
  });

  it("writes the home folder as ~ when the path is the canonical target of the home folder", async () => {
    const canonicalRoot = realpathSync(root);
    await readRead(join(canonicalRoot, "project"), join(canonicalRoot, "project", "config.json"));
    const log = readFileSync(join(stateDir, "audit-enforcement.log"), "utf8");
    assert.doesNotMatch(log, new RegExp(canonicalRoot.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")));
    assert.match(log, /"cwd":"~\/project"/);
  });

  it("does not alter a sibling folder whose name starts with the home folder", async () => {
    await readRead(join(root + "2", "app"), join(root + "2", "app", "config.json"));
    const log = readFileSync(join(stateDir, "audit-enforcement.log"), "utf8");
    assert.match(log, new RegExp(`"cwd":"${root.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}2/app"`));
  });
});

describe("audit writes when stderr fails", () => {
  it("writes the audit files before stderr, and a stderr failure keeps the block", async () => {
    const realWrite = process.stderr.write;
    process.stderr.write = (() => {
      throw new Error("EPIPE: broken pipe");
    }) as typeof process.stderr.write;
    try {
      const result = (await readRead(join(root, "project"), join(root, "project", "config.json"))) as { block?: boolean };
      assert.equal(result.block, true);
    } finally {
      process.stderr.write = realWrite;
    }
    assert.equal(existsSync(join(stateDir, "audit-enforcement.log")), true);
    assert.equal(existsSync(join(stateDir, "audit.log")), true);
  });
});
