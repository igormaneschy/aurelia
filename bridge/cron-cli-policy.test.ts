import { after, describe, it } from "node:test";
import { mkdirSync, mkdtempSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { homedir, tmpdir } from "node:os";
import { join } from "node:path";
import assert from "node:assert";
import { evaluateToolPolicy, installSecurityHook } from "./index.ts";
import type { SecurityContext } from "./index.ts";

// The cases below describe the enforce stage (soft rules block). Record-stage
// behaviour is covered by tool-policy-enforcement.test.ts and bash-policy.test.ts.
function evaluateToolPolicyEnforced(
  toolName: string,
  input: Record<string, unknown>,
  security: Parameters<typeof evaluateToolPolicy>[2],
  cronCLIPath?: string,
): ReturnType<typeof evaluateToolPolicy> {
  return evaluateToolPolicy(toolName, input, security, cronCLIPath, true);
}

const CLI = "/usr/local/bin/aurelia";

function execSafe(): SecurityContext {
  return { enabled: true, profile: "execute_safe", mode: "block", cwd: "/work", request_source: "cron" };
}

function decide(command: string, cliPath: string | undefined): string {
  return evaluateToolPolicyEnforced("Bash", { command }, execSafe(), cliPath).decision;
}

describe("cron CLI grant through evaluateToolPolicy", () => {
  it("allows the granted add command at the supplied daemon path", () => {
    const cmd = `"${CLI}" cron add "0 9 * * 1-5" "Me mande o resumo" --chat-id -1001 --owner-user-id 100`;
    assert.equal(decide(cmd, CLI), "allow");
  });

  it("allows the granted once command", () => {
    const cmd = `"${CLI}" cron once "2026-12-25T09:00:00-03:00" "revisar emails" --chat-id -1001`;
    assert.equal(decide(cmd, CLI), "allow");
  });

  it("denies the same command when no daemon path was granted", () => {
    const cmd = `"${CLI}" cron add "0 9 * * *" "task" --chat-id -1001`;
    assert.equal(decide(cmd, undefined), "block");
  });

  it("denies cron list and other verbs even at the granted path", () => {
    assert.equal(decide(`"${CLI}" cron list --chat-id -1001`, CLI), "block");
    assert.equal(decide(`"${CLI}" cron del abc123`, CLI), "block");
  });

  it("denies a relative --cwd", () => {
    const cmd = `"${CLI}" cron add "0 9 * * *" "task" --chat-id -1001 --cwd etc`;
    assert.equal(decide(cmd, CLI), "block");
  });

  it("denies shell composition appended to the granted command", () => {
    const cmd = `"${CLI}" cron add "0 9 * * *" "task" --chat-id -1001; id`;
    assert.equal(decide(cmd, CLI), "block");
  });

  it("allows a granted cron add whose prompt names a destructive command: the prompt is prose", () => {
    const cmd = `"${CLI}" cron add "0 9 * * *" "sudo rm -rf /" --chat-id -1001`;
    assert.equal(decide(cmd, CLI), "allow");
  });
});

describe("Write and Edit cannot reach the granted CLI path", () => {
  const WRITE_CWD = "/work";
  const CLI_IN_CWD = "/work/bin/aurelia";
  const profiles = ["execute_safe", "edit_project"] as const;
  for (const profile of profiles) {
    const ctx: SecurityContext = { enabled: true, profile, mode: "block", cwd: WRITE_CWD, request_source: "cron" };
    for (const tool of ["Write", "Edit"]) {
      it(`${profile}: ${tool} to the granted path is refused`, () => {
        assert.equal(evaluateToolPolicyEnforced(tool, { path: CLI_IN_CWD }, ctx, CLI_IN_CWD).decision, "block");
      });
      it(`${profile}: ${tool} to a spelling of the granted path is refused`, () => {
        assert.equal(evaluateToolPolicyEnforced(tool, { path: "/work/bin/./aurelia" }, ctx, CLI_IN_CWD).decision, "block");
      });
    }
    it(`${profile}: Write elsewhere in the cwd is still allowed`, () => {
      assert.equal(evaluateToolPolicyEnforced("Write", { path: "/work/notes.md" }, ctx, CLI_IN_CWD).decision, "allow");
    });
  }
});

describe("installSecurityHook carries the granted CLI path to the policy", () => {
  it("allows the granted command only when the path was installed", async () => {
    type HookAgent = Parameters<typeof installSecurityHook>[0];
    const signal = new AbortController().signal;
    const command = `"${CLI}" cron add "0 9 * * 1-5" "task" --chat-id -1001`;
    const withPath: HookAgent = { beforeToolCall: async () => undefined };
    const restore = installSecurityHook(withPath, execSafe(), () => {}, CLI);
    const granted = await withPath.beforeToolCall!({ toolCall: { name: "Bash" }, args: { command } } as Parameters<NonNullable<HookAgent["beforeToolCall"]>>[0], signal);
    assert.equal(granted, undefined);
    restore();

    const withoutPath: HookAgent = { beforeToolCall: async () => undefined };
    installSecurityHook(withoutPath, execSafe(), () => {}, undefined, true);
    const denied = await withoutPath.beforeToolCall!({ toolCall: { name: "Bash" }, args: { command } } as Parameters<NonNullable<HookAgent["beforeToolCall"]>>[0], signal);
    assert.notEqual(denied, undefined);
  });
});
describe("Write/Edit target resolution uses the session cwd and real files", () => {
  const root = mkdtempSync(join(tmpdir(), "cli-policy-"));
  const bin = join(root, "bin");
  const cli = join(bin, "aurelia");
  mkdirSync(bin);
  writeFileSync(cli, "#!/bin/sh\n");
  const linkToCli = join(root, "link");
  symlinkSync(cli, linkToCli);
  const linkdir = join(root, "linkdir");
  symlinkSync(bin, linkdir);
  const goneCli = join(root, "gone", "aurelia");
  const dangling = join(root, "dangling");
  symlinkSync(goneCli, dangling);
  const missingCli = join(bin, "aurelia-next");
  const homeCli = join(homedir(), ".aurelia-policy-test", "aurelia");
  after(() => rmSync(root, { recursive: true, force: true }));

  const ctx: SecurityContext = { enabled: true, profile: "execute_safe", mode: "block", cwd: root, request_source: "cron" };
  const blocked = (path: string, granted: string) => evaluateToolPolicyEnforced("Write", { path }, ctx, granted).decision === "block";

  it("bin/aurelia relative to the session cwd is the granted CLI", () => assert.ok(blocked("bin/aurelia", cli)));
  it("./bin/../bin/aurelia is the granted CLI", () => assert.ok(blocked("./bin/../bin/aurelia", cli)));
  it("a symlink to the CLI is the granted CLI", () => assert.ok(blocked(linkToCli, cli)));
  it("a file under a symlinked directory is the granted CLI", () => assert.ok(blocked(join(linkdir, "aurelia"), cli)));
  it("a dangling symlink to the CLI is the granted CLI", () => assert.ok(blocked(dangling, goneCli)));
  it("the missing CLI path is refused", () => assert.ok(blocked(goneCli, goneCli)));
  it("a missing name under a symlinked directory is refused when it is the CLI", () =>
    assert.ok(blocked(join(linkdir, "aurelia-next"), missingCli)));
  it("the ~ form names the home folder", () => assert.ok(blocked("~/.aurelia-policy-test/aurelia", homeCli)));
  it("another file in bin stays writable", () =>
    assert.equal(evaluateToolPolicyEnforced("Write", { path: join(bin, "notes.txt") }, ctx, cli).decision, "allow"));
  it("a relative file in the cwd stays writable", () =>
    assert.equal(evaluateToolPolicyEnforced("Write", { path: "notes.md" }, ctx, cli).decision, "allow"));
});