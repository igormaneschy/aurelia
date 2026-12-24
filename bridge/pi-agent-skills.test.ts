import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createReadTool } from "@earendil-works/pi-coding-agent";
import { runToolCall } from "@earendil-works/pi-agent-core";
import type { AssistantMessage } from "@earendil-works/pi-ai";
import { DEFAULT_SENSITIVE_PATTERNS, evaluateToolPolicy, installSecurityHook, type AuditEntry, type SecurityContext } from "./index.ts";

// The PI agent folder (~/.pi/agent) holds skills, context and prompts that the SDK
// reads with the read tool. ~/.aurelia/pi-agent links to them. A temporary HOME
// and dummy files only; the real home directory is never touched.

const savedHome = process.env.HOME;
const home = mkdtempSync(join(tmpdir(), "pi-skills-home-"));
process.env.HOME = home;
after(() => {
  process.env.HOME = savedHome;
  rmSync(home, { recursive: true, force: true });
});

const project = join(home, "project");
const agentDir = join(home, ".pi", "agent");
const skillDir = join(agentDir, "skills", "demo");
const aureliaAgent = join(home, ".aurelia", "pi-agent");
const secretDir = join(home, "secret", ".ssh");
mkdirSync(project, { recursive: true });
mkdirSync(skillDir, { recursive: true });
mkdirSync(join(agentDir, "extensions"), { recursive: true });
mkdirSync(join(agentDir, "sessions"), { recursive: true });
mkdirSync(aureliaAgent, { recursive: true });
mkdirSync(secretDir, { recursive: true });
writeFileSync(join(skillDir, "SKILL.md"), "# demo skill\n");
writeFileSync(join(skillDir, "auth.json"), "{\"dummy\": true}\n");
writeFileSync(join(secretDir, "id_rsa"), "dummy\n");
writeFileSync(join(agentDir, "settings.json"), "{}\n");
symlinkSync(join(agentDir, "skills"), join(aureliaAgent, "skills"));
symlinkSync(secretDir, join(skillDir, "keylink"));
const sharedTool = join(home, "shared-skills", "tool");
mkdirSync(sharedTool, { recursive: true });
writeFileSync(join(sharedTool, "SKILL.md"), "# shared\n");
symlinkSync(sharedTool, join(agentDir, "skills", "shared"));

function sec(overrides: Partial<SecurityContext> = {}): SecurityContext {
  return { enabled: true, profile: "execute_safe", mode: "block", cwd: project, sensitive_paths: DEFAULT_SENSITIVE_PATTERNS, allowed_outside_cwd: [], ...overrides };
}

function decide(tool: string, input: Record<string, unknown>, enforce = false) {
  return evaluateToolPolicy(tool, input, sec(), undefined, enforce);
}

const tools = [createReadTool(project)];
const assistantMessage = {} as unknown as AssistantMessage;

async function read(path: string, enforce: boolean) {
  const entries: AuditEntry[] = [];
  const agent = { beforeToolCall: async () => undefined };
  installSecurityHook(agent, sec(), (e) => entries.push(e), undefined, enforce);
  const out = await runToolCall(
    { type: "toolCall", id: "t-read", name: "read", arguments: { path } } as never,
    { tools, assistantMessage, context: { messages: [], tools: [] } as never, beforeToolCall: agent.beforeToolCall } as never,
  );
  return { out, entry: entries.at(-1) };
}

describe("PI agent skills through the real read tool", () => {
  it("allows a lowercase read of SKILL.md through the agent-dir symlink, with no outside_cwd record", async () => {
    const { out, entry } = await read(join(aureliaAgent, "skills", "demo", "SKILL.md"), false);
    assert.equal(out.isError, false);
    assert.equal(entry?.decision, "allow");
    assert.equal(entry?.rule ?? "", "");
  });

  it("blocks auth.json beside the skill in both stages", async () => {
    for (const enforce of [false, true]) {
      const { out, entry } = await read(join(aureliaAgent, "skills", "demo", "auth.json"), enforce);
      assert.equal(out.isError, true, `enforce=${enforce}`);
      assert.equal(entry?.rule, "sensitive_path");
    }
  });

  it("blocks a symlink inside skills that leads to a credential outside .pi", async () => {
    const { out, entry } = await read(join(skillDir, "keylink", "id_rsa"), false);
    assert.equal(out.isError, true);
    assert.equal(entry?.rule, "sensitive_path");
  });

  it("treats a skill folder symlinked to a shared repo as at most soft", async () => {
    const recorded = await read(join(agentDir, "skills", "shared", "SKILL.md"), false);
    assert.notEqual(recorded.entry?.decision, "block");
    const enforced = await read(join(agentDir, "skills", "shared", "SKILL.md"), true);
    assert.notEqual(enforced.entry?.rule, "sensitive_path");
  });

  it("keeps Write and Edit inside the agent folder hard blocked", () => {
    assert.equal(decide("write", { path: join(skillDir, "new.md") }).decision, "block");
    assert.equal(decide("edit", { path: join(skillDir, "SKILL.md") }).decision, "block");
  });

  it("keeps extensions, settings and sessions hard blocked", () => {
    for (const p of [join(agentDir, "settings.json"), join(agentDir, "extensions", "x.ts"), join(agentDir, "sessions", "s.jsonl")]) {
      assert.equal(decide("read", { path: p }).decision, "block", p);
    }
  });

  it("allows Grep and LS on the skills directory, and a Bash run of a skill script gets no hard block", () => {
    assert.notEqual(decide("grep", { path: join(skillDir, "..") }).decision, "block");
    assert.notEqual(decide("ls", { path: join(aureliaAgent, "skills") }).decision, "block");
    const bash = decide("bash", { command: `bash ${join(skillDir, "run.sh")}` }, true);
    assert.notEqual(bash.rule, "sensitive_path");
  });
});

describe("project and package skills (the SDK loads these as skills)", () => {
  const projectSkill = join(project, ".pi", "skills", "local");
  const packageRoot = join(agentDir, "npm", "node_modules", "demo-pkg");
  const packageSkill = join(packageRoot, "skills", "pkg");
  before(() => {
    mkdirSync(projectSkill, { recursive: true });
    mkdirSync(packageSkill, { recursive: true });
    writeFileSync(join(projectSkill, "SKILL.md"), "# local skill\n");
    writeFileSync(join(projectSkill, "auth.json"), "{}\n");
    writeFileSync(join(packageSkill, "SKILL.md"), "# package skill\n");
    writeFileSync(join(packageRoot, "index.js"), "module.exports = {};\n");
  });
  it("allows a lowercase read of a project skill file, with no outside_cwd record", async () => {
    const { out, entry } = await read(join(projectSkill, "SKILL.md"), false);
    assert.equal(out.isError, false);
    assert.equal(entry?.rule ?? "", "");
  });
  it("blocks auth.json beside a project skill", async () => {
    const { out, entry } = await read(join(projectSkill, "auth.json"), true);
    assert.equal(out.isError, true);
    assert.equal(entry?.rule, "sensitive_path");
  });
  it("blocks a write into a project skill folder", () => {
    assert.equal(decide("write", { path: join(projectSkill, "new.md") }).decision, "block");
  });
  it("allows a read of a package skill file", async () => {
    const { out } = await read(join(packageSkill, "SKILL.md"), false);
    assert.equal(out.isError, false);
  });
  it("blocks package code that is not a skill", () => {
    assert.equal(decide("read", { path: join(packageRoot, "index.js") }).decision, "block");
  });
});
describe("Write and Edit under the PI agent folders are hard", () => {
  it("blocks a write into an Aurelia agent skill folder", () => {
    assert.equal(decide("write", { path: join(aureliaAgent, "skills", "demo", "new.md") }).decision, "block");
  });
  it("blocks an edit under the Aurelia npm packages", () => {
    assert.equal(decide("edit", { path: join(aureliaAgent, "npm", "node_modules", "demo-pkg", "index.js") }).decision, "block");
  });
});
