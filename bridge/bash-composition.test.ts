import { afterEach, beforeEach, describe, it } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { compositionShape, type CompositionShape } from "./bash-composition.ts";
import { auditProgram, parseBash } from "./bash-policy.ts";
import { DEFAULT_SENSITIVE_PATTERNS, installSecurityHook, type SecurityContext } from "./index.ts";

const SHAPES: CompositionShape[] = ["simple", "pipe", "sequence", "conditional", "redirect", "mixed", "unknown"];

describe("compositionShape", () => {
  const table: [string, CompositionShape][] = [
    ["git status", "simple"],
    ["cat a.txt | grep x", "pipe"],
    ["make build; make test", "sequence"],
    ["git log\nmake", "sequence"],
    ["sleep 1 &", "sequence"],
    ["go build && go test", "conditional"],
    ["false || echo no", "conditional"],
    ["echo hi > out.txt", "redirect"],
    ["cat < in.txt", "redirect"],
    ["git status 2>&1", "redirect"],
    ["make test >& out.log", "redirect"],
    ["make test &> out.log", "redirect"],
    ["make test &>> out.log", "redirect"],
    ["make 2>&1 | tee log", "mixed"],
    ["cat a | grep b > out", "mixed"],
    ["go test && cat x | wc", "mixed"],
    ["echo $(date)", "unknown"],
    ['echo "$(date)"', "unknown"],
    ["echo \"`date`\"", "unknown"],
    ["echo `date`", "unknown"],
    ["(cd x && make)", "unknown"],
    ['echo "unclosed', "unknown"],
  ];
  for (const [command, shape] of table) {
    it(`classifies ${JSON.stringify(command)} as ${shape}`, () => {
      assert.equal(compositionShape(command), shape);
    });
  }

  it("keeps quoted and escaped separators and substitutions as plain text", () => {
    assert.equal(compositionShape("echo '$(date)'"), "simple");
    assert.equal(compositionShape('echo "a; b"'), "simple");
    assert.equal(compositionShape('echo "a \\" b; c"'), "simple");
    assert.equal(compositionShape("echo \\$HOME"), "simple");
  });

  it("reduces private arguments and names to the fixed enum", () => {
    const shape = compositionShape('cat ~/secret-token-XYZ.txt | grep "password123"; rm -rf /private/dir');
    assert.ok(SHAPES.includes(shape), `unexpected shape ${shape}`);
    assert.equal(shape, "mixed");
  });
});

describe("parseBash segments are unchanged", () => {
  // Expectations pin the shipped lexer; the classifier must not change them.
  const texts = (command: string) => parseBash(command).segments.map((seg) => seg.map((t) => t.text));
  it("splits on && and || and keeps the operands", () => {
    assert.deepEqual(texts("a && b"), [["a"], ["b"]]);
    assert.deepEqual(texts("a||b"), [["a"], ["b"]]);
  });
  it("splits on pipes and redirects", () => {
    assert.deepEqual(texts("cat a | grep b > out"), [["cat", "a"], ["grep", "b"], ["out"]]);
  });
  it("keeps a separator inside single quotes as text", () => {
    assert.deepEqual(texts("echo 'x; y'"), [["echo", "x; y"]]);
  });
});

describe("auditProgram with composed commands", () => {
  it("keeps other when any segment runs a program outside AUDIT_PROGRAMS", () => {
    assert.equal(auditProgram("echo ok; cargo test"), "other");
    assert.equal(auditProgram("git status && cargo build"), "other");
  });
});

describe("audit lines carry the composition shape", () => {
  let home = "";
  let savedHome: string | undefined;
  beforeEach(() => {
    savedHome = process.env.AURELIA_HOME;
    home = mkdtempSync(join(tmpdir(), "aurelia-composition-test-"));
    process.env.AURELIA_HOME = home;
  });
  afterEach(() => {
    if (savedHome === undefined) delete process.env.AURELIA_HOME;
    else process.env.AURELIA_HOME = savedHome;
    rmSync(home, { recursive: true, force: true });
  });

  const sec = { enabled: true, profile: "execute_safe", mode: "block", cwd: "/work/project", sensitive_paths: DEFAULT_SENSITIVE_PATTERNS, allowed_outside_cwd: [] } as SecurityContext;

  async function runBash(command: string): Promise<void> {
    const agent = { beforeToolCall: async (..._args: unknown[]): Promise<unknown> => undefined };
    installSecurityHook(agent as never, sec, undefined, undefined, false);
    await agent.beforeToolCall({ toolCall: { name: "bash" }, args: { command } }, new AbortController().signal);
  }

  it("writes a hard block's shape to both the audit log and the enforcement log", async () => {
    await runBash("cat .env | wc -l");
    const auditLine = readFileSync(join(home, "audit.log"), "utf8");
    const enforcementLine = readFileSync(join(home, "audit-enforcement.log"), "utf8");
    assert.match(auditLine, /"composition":"pipe"/);
    assert.match(enforcementLine, /"enforcement":"enforced".*"composition":"pipe"/);
  });

  it("writes a soft (recorded) composed command's shape to the enforcement log", async () => {
    await runBash("ls -la 2>&1 | wc -l");
    const enforcementLine = readFileSync(join(home, "audit-enforcement.log"), "utf8");
    assert.match(enforcementLine, /"enforcement":"recorded".*"composition":"mixed"/);
  });
});
