import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { DEFAULT_SENSITIVE_PATTERNS, evaluateToolPolicy, type SecurityContext } from "./index.ts";
import { isAllowedReactCommand } from "./bash-policy.ts";

const CLI = "/usr/local/bin/aurelia";

function ctx(overrides: Partial<SecurityContext> = {}): SecurityContext {
  return {
    enabled: true,
    profile: "execute_safe",
    mode: "block",
    cwd: "/work/project",
    sensitive_paths: DEFAULT_SENSITIVE_PATTERNS,
    allowed_outside_cwd: [],
    ...overrides,
  };
}

function bash(command: string, enforce: boolean, cli: string | undefined = CLI) {
  return evaluateToolPolicy("bash", { command }, ctx(), cli, enforce);
}

describe("bash hard rules block in both stages", () => {
  for (const enforce of [false, true]) {
    it(`blocks credential reads, composed or not (enforce=${enforce})`, () => {
      assert.equal(bash("cat ~/.ssh/id_rsa", enforce).decision, "block");
      assert.equal(bash("true && cat ~/.ssh/id_rsa", enforce).decision, "block");
      assert.equal(bash("cat .env", enforce).decision, "block");
    });

    it(`blocks state files and daemon verbs other than add, once and react (enforce=${enforce})`, () => {
      assert.equal(bash('sqlite3 ~/.aurelia/cron.db "select 1"', enforce).decision, "block");
      assert.equal(bash(`"${CLI}" cron del abc`, enforce).decision, "block");
      assert.equal(bash("aurelia cron list", enforce).decision, "block");
      assert.equal(bash("echo ok; aurelia telegram send x", enforce).decision, "block");
    });
  }
});

describe("bash token matching", () => {
  it("does not treat .environment or myapp.pi.ts as sensitive", () => {
    assert.notEqual(bash("cat .environment", false).decision, "block");
    assert.notEqual(bash("cat myapp.pi.ts", false).decision, "block");
  });

  it("treats a quoted message with spaces as prose, but checks a quoted single word", () => {
    assert.notEqual(bash('git commit -m "fix .env handling"', false).decision, "block");
    assert.equal(bash('git commit -m ".env"', false).decision, "block");
  });
});

describe("ordinary commands are never hard-blocked", () => {
  const ordinary = [
    "go test ./...",
    "git status",
    "git diff",
    'git commit -m "update notes"',
    "ls",
    "cat README.md",
    "cmd | head",
    "make test",
    "cd x && go build ./...",
  ];
  for (const command of ordinary) {
    it(`stage 1 allows ${JSON.stringify(command)} (recorded or allowed)`, () => {
      const d = bash(command, false);
      assert.notEqual(d.decision, "block", d.reason);
    });
  }

  it("stage 2 keeps safe build, test and git status allowed", () => {
    assert.equal(bash("go test ./...", true).decision, "allow");
    assert.equal(bash("git status", true).decision, "allow");
    assert.equal(bash("make test", true).decision, "allow");
  });

  it("stage 2 blocks composition and off-allowlist commands with their rule codes", () => {
    assert.equal(bash("ls", true).rule, "bash_allowlist");
    assert.equal(bash("cmd | head", true).rule, "composition");
    assert.equal(bash("cd x && go build ./...", true).rule, "composition");
  });
});

describe("telegram react exact shape", () => {
  it("allows the prompt's react shape at the daemon path", () => {
    assert.equal(isAllowedReactCommand(`"${CLI}" telegram react -1001234 42 👍`, CLI), true);
    assert.equal(bash(`${CLI} telegram react -1001234 42 ❤️`, true).decision, "allow");
  });

  it("refuses react with a bad message id, a different path, or extra words", () => {
    assert.equal(isAllowedReactCommand(`${CLI} telegram react -1001234 0 👍`, CLI), false);
    assert.equal(isAllowedReactCommand(`/tmp/aurelia telegram react -1001234 42 👍`, CLI), false);
    assert.equal(isAllowedReactCommand(`${CLI} telegram react -1001234 42 👍 extra`, CLI), false);
  });
});
