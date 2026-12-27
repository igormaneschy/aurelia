import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { DEFAULT_SENSITIVE_PATTERNS, evaluateToolPolicy, type SecurityContext } from "./index.ts";

const CLI = "/usr/local/bin/aurelia";
const ctx: SecurityContext = { enabled: true, profile: "execute_safe", mode: "block", cwd: "/work/project", sensitive_paths: DEFAULT_SENSITIVE_PATTERNS, allowed_outside_cwd: [] };

function bash(command: string, enforce = false) {
  return evaluateToolPolicy("bash", { command }, ctx, CLI, enforce);
}

describe("env rule is narrow", () => {
  it("does not block echo of an ordinary variable", () => {
    assert.notEqual(bash("echo $HOME").rule, "env_access");
    assert.notEqual(bash("echo $PATH").rule, "env_access");
  });

  it("blocks echo of a secret-looking variable in any case", () => {
    assert.equal(bash("echo $GITHUB_TOKEN").rule, "env_access");
    assert.equal(bash("echo ${api_key}").rule, "env_access");
    assert.equal(bash("echo $db_Password").rule, "env_access");
  });

  it("keeps env, printenv, bare export and export -p hard", () => {
    for (const command of ["env", "printenv", "export", "export -p"]) {
      assert.equal(bash(command).decision, "block", command);
      assert.equal(bash(command).rule, "env_access", command);
    }
  });

  it("makes export NAME=value soft", () => {
    assert.notEqual(bash("export FOO=bar").decision, "block");
    assert.equal(bash("export FOO=bar", true).rule, "bash_allowlist");
  });

  it("checks every segment of a composed command", () => {
    assert.equal(bash("true && printenv").rule, "env_access");
    assert.equal(bash("echo ok; echo $SECRET_KEY").rule, "env_access");
  });
});

describe("quoted and assigned names", () => {
  it("blocks a quoted sensitive name with no whitespace", () => {
    assert.equal(bash('cat ".env"').rule, "sensitive_path");
    assert.equal(bash("cat 'id_rsa'").rule, "sensitive_path");
  });

  it("blocks the value of --file= and of an assignment", () => {
    assert.equal(bash("grep x --file=.env").rule, "sensitive_path");
    assert.equal(bash("F=.env cat README.md").rule, "sensitive_path");
  });

  it("checks the command given to bash -c, sh -c and eval", () => {
    assert.equal(bash('bash -c "cat .env"').rule, "sensitive_path");
    assert.equal(bash("sh -c 'cat ~/.ssh/id_rsa'").rule, "sensitive_path");
    assert.equal(bash('eval "cat .env"').rule, "sensitive_path");
  });

  it("keeps quoted prose allowed", () => {
    assert.notEqual(bash('git commit -m "fix .env loading"').decision, "block");
    assert.notEqual(bash('echo "hello .env"').decision, "block");
    assert.notEqual(bash('git commit -m "say \\"hi\\" .env please"').decision, "block");
  });

  it("scans the raw text when quoting is unbalanced, and records composition", () => {
    const blocked = bash('cat ".env');
    assert.equal(blocked.decision, "block");
    assert.equal(blocked.rule, "sensitive_path");
    const soft = bash('cat "README.md', true);
    assert.equal(soft.rule, "composition");
  });
});
