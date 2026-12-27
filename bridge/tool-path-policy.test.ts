import { after, describe, it } from "node:test";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import assert from "node:assert";
import { evaluateToolPolicy, DEFAULT_SENSITIVE_PATTERNS } from "./index.ts";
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

const CWD = "/home/user/project";
const CLI = "/home/user/project/bin/aurelia";
const PATH_TOOLS = ["Read", "Write", "Edit", "Grep", "Glob", "LS"];

function ctx(overrides: Partial<SecurityContext> = {}): SecurityContext {
  return {
    enabled: true,
    profile: "execute_safe",
    mode: "block",
    cwd: CWD,
    sensitive_paths: DEFAULT_SENSITIVE_PATTERNS,
    allowed_outside_cwd: ["/tmp"],
    ...overrides,
  };
}

function decide(tool: string, path: string, c: SecurityContext = ctx(), cli?: string): string {
  return evaluateToolPolicyEnforced(tool, { path }, c, cli).decision;
}

describe("file:// targets are judged by the path the SDK opens", () => {
  for (const tool of PATH_TOOLS) {
    it(`${tool} blocks file:///etc/passwd`, () => {
      assert.equal(decide(tool, "file:///etc/passwd"), "block");
    });
  }
  it("Read blocks file://localhost/etc/passwd", () => {
    assert.equal(decide("Read", "file://localhost/etc/passwd"), "block");
  });
  it("Read blocks a percent-encoded dot-env (%2Eenv) inside cwd", () => {
    assert.equal(decide("Read", "file:///home/user/project/%2Eenv"), "block");
  });
  it("Read blocks a percent-encoded config directory (.aurelia%2Fconfig)", () => {
    assert.equal(decide("Read", "file:///home/user/project/.aurelia%2Fconfig/app.json"), "block");
  });
  it("Read blocks a malformed file URL with a clear reason", () => {
    const d = evaluateToolPolicyEnforced("Read", { path: "file://%zz/notes.md" }, ctx());
    assert.equal(d.decision, "block");
    assert.match(d.reason ?? "", /cannot resolve path/);
  });
  it("Read blocks a file URL with a remote host", () => {
    assert.equal(decide("Read", "file://server/share/notes.md"), "block");
  });
  it("Read allows a file URL inside cwd", () => {
    assert.equal(decide("Read", "file:///home/user/project/notes.md"), "allow");
  });
  it("Read allows a file URL inside allowed_outside_cwd", () => {
    assert.equal(decide("Read", "file:///tmp/log.txt"), "allow");
  });
  it("Write blocks the granted CLI named by a file URL", () => {
    assert.equal(decide("Write", "file://" + CLI, ctx(), CLI), "block");
  });
  it("Edit blocks the granted CLI written relative to cwd", () => {
    assert.equal(decide("Edit", "bin/aurelia", ctx(), CLI), "block");
  });
  it("Write leaves a sibling of the granted CLI writable", () => {
    assert.equal(decide("Write", "bin/notes.txt", ctx(), CLI), "allow");
  });
});

describe("home-folder expansion matches the SDK", () => {
  it("Read blocks ~/notes.md (expands outside cwd)", () => {
    assert.equal(decide("Read", "~/notes.md"), "block");
  });
  it("Read blocks ~/.ssh/id_rsa", () => {
    assert.equal(decide("Read", "~/.ssh/id_rsa"), "block");
  });
});

describe("spellings the SDK tries for read-like tools", () => {
  const sensitive = ctx({
    sensitive_paths: ["photo 1 PM.png", "photo 2\u202FPM.png", "it\u2019s.pem", "cafe\u0301.key"],
  });
  it("Read blocks a narrow-no-break-space name whose plain-space spelling is sensitive", () => {
    assert.equal(decide("Read", "photo 1\u202FPM.png", sensitive), "block");
  });
  it("Edit blocks a plain-space AM/PM name whose narrow-no-break-space spelling is sensitive", () => {
    assert.equal(decide("Edit", "photo 2 PM.png", sensitive), "block");
  });
  it("Read blocks a straight-apostrophe name whose curly spelling is sensitive", () => {
    assert.equal(decide("Read", "it's.pem", sensitive), "block");
  });
  it("Read blocks a precomposed name whose decomposed (NFD) spelling is sensitive", () => {
    assert.equal(decide("Read", "caf\u00e9.key", sensitive), "block");
  });
  it("Write does not try spellings, so the straight name stays allowed", () => {
    assert.equal(decide("Write", "it's.pem", sensitive), "allow");
  });
  it("Write does not try spellings, so the literal narrow-no-break-space name stays allowed", () => {
    assert.equal(decide("Write", "photo 1\u202FPM.png", sensitive), "allow");
  });
});

describe("ordinary paths keep their decisions", () => {
  const ordinary: Array<[string, string, string]> = [
    ["Read", "src/index.ts", "allow"],
    ["Read", "/home/user/project/src/index.ts", "allow"],
    ["Read", "../secret.txt", "block"],
    ["Read", "/etc/passwd", "block"],
    ["Read", "src/../../outside.txt", "block"],
    ["Read", "/tmp/../etc/passwd", "block"],
    ["Read", "/tmp/log.txt", "allow"],
    ["Read", ".env", "block"],
    ["Read", "config.json", "block"],
    ["Grep", "src", "allow"],
    ["Glob", "/etc", "block"],
    ["LS", ".", "allow"],
    ["Write", "src/new.ts", "allow"],
    ["Write", "/etc/x", "block"],
    ["Write", "../x", "block"],
    ["Edit", ".pi/settings.json", "block"],
    ["Write", ".env", "block"],
  ];
  for (const [tool, path, expected] of ordinary) {
    it(`${tool} ${path} -> ${expected}`, () => {
      assert.equal(decide(tool, path), expected);
    });
  }
  it("warn mode records an outside Read instead of blocking it", () => {
    const d = evaluateToolPolicyEnforced("Read", { path: "/etc/passwd" }, ctx({ mode: "warn" }));
    assert.equal(d.decision, "would_block");
    assert.equal(d.rule, "outside_cwd");
  });
  it("warn mode still blocks a sensitive Write", () => {
    assert.equal(decide("Write", ".env", ctx({ mode: "warn" })), "block");
  });
  it("a cwd that sits under a sensitive-looking folder does not block its own files", () => {
    assert.equal(decide("Read", "src/index.ts", ctx({ cwd: "/home/user/.pi/project" })), "allow");
  });
});
describe("a cwd inside a sensitive folder does not hide its credentials", () => {
  const pi = ctx({ cwd: "/home/u/.pi/agent" });
  it("Read blocks the absolute auth.json that 764b2c3 blocked", () => {
    assert.equal(decide("Read", "/home/u/.pi/agent/auth.json", pi), "block");
  });
  it("Read blocks auth.json reached by a relative path", () => {
    assert.equal(decide("Read", "auth.json", pi), "block");
  });
  for (const name of ["models.json", "mcp.json"]) {
    it(`Read blocks ${name} reached by a relative path`, () => {
      assert.equal(decide("Read", name, pi), "block");
    });
  }
  it("Read blocks auth.json reached by a file URL", () => {
    assert.equal(decide("Read", "file:///home/u/.pi/agent/auth.json", pi), "block");
  });
  it("Read still allows an ordinary relative file in the .pi cwd", () => {
    assert.equal(decide("Read", "notes.md", pi), "allow");
  });
  it("Read still blocks an absolute path under .pi, as 764b2c3 did", () => {
    assert.equal(decide("Read", "/home/u/.pi/agent/notes.md", pi), "block");
  });
  it("Read blocks a relative config/app.json in a cwd inside .aurelia", () => {
    assert.equal(decide("Read", "config/app.json", ctx({ cwd: "/home/u/.aurelia" })), "block");
  });
  it("Read blocks the absolute config/app.json in a cwd inside .aurelia", () => {
    assert.equal(decide("Read", "/home/u/.aurelia/config/app.json", ctx({ cwd: "/home/u/.aurelia" })), "block");
  });
  it("Read blocks a relative file under .ssh in a cwd inside .ssh", () => {
    assert.equal(decide("Read", "known_hosts", ctx({ cwd: "/home/u/.ssh" })), "block");
  });
  it("Read blocks a relative file under .notebooklm in a cwd inside it", () => {
    assert.equal(decide("Read", "state.json", ctx({ cwd: "/home/u/.notebooklm" })), "block");
  });
});

describe("the granted cron CLI is refused for writes in every mode", () => {
  const warn = ctx({ mode: "warn" });
  it("warn mode refuses a write to the CLI inside cwd", () => {
    assert.equal(decide("Write", "bin/aurelia", warn, CLI), "block");
  });
  it("warn mode refuses an edit to the CLI inside cwd", () => {
    assert.equal(decide("Edit", "bin/aurelia", warn, CLI), "block");
  });
  it("warn mode refuses a write to a CLI outside cwd", () => {
    assert.equal(decide("Write", "/opt/aurelia/bin/aurelia", warn, "/opt/aurelia/bin/aurelia"), "block");
  });
  it("block mode refuses a write to a CLI outside cwd", () => {
    assert.equal(decide("Write", "/opt/aurelia/bin/aurelia", ctx(), "/opt/aurelia/bin/aurelia"), "block");
  });
});

describe("a filesystem error while checking the granted CLI is a refusal with a reason", () => {
  const root = mkdtempSync(join(tmpdir(), "cli-check-"));
  after(() => rmSync(root, { recursive: true, force: true }));
  // A name longer than NAME_MAX makes realpath fail with ENAMETOOLONG (not ENOENT),
  // so the check cannot tell whether the target is the granted binary.
  const longName = "a".repeat(300);
  for (const mode of ["block", "warn"] as const) {
    it(`${mode} mode refuses the write with a reason instead of throwing`, () => {
      const d = evaluateToolPolicyEnforced(
        "Write",
        { path: join(root, longName) },
        ctx({ cwd: root, mode }),
        join(root, "bin", "aurelia"),
      );
      assert.equal(d.decision, "block");
      assert.match(d.reason ?? "", /^cannot verify that .* is not the cron CLI: /);
    });
  }
});
describe(".pi exemption applies only when cwd is .pi or inside it", () => {
  const TOOLS = ["Read", "Write", "Edit"];
  const project = ctx({ cwd: "/home/user/project" });
  for (const tool of TOOLS) {
    it(`${tool} blocks %2Epi/extensions/x.ts by file URL in a project cwd`, () => {
      assert.equal(decide(tool, "file:///home/user/project/%2Epi/extensions/x.ts", project), "block");
    });
    it(`${tool} blocks %2Epi/settings.json by file URL in a project cwd`, () => {
      assert.equal(decide(tool, "file:///home/user/project/%2Epi/settings.json", project), "block");
    });
  }

  const nested = ctx({ cwd: "/home/user/.pi/project" });
  for (const tool of TOOLS) {
    it(`${tool} blocks a nested .pi reached by file URL in a .pi cwd`, () => {
      assert.equal(decide(tool, "file:///home/user/.pi/project/%2Epi/extensions/x.ts", nested), "block");
    });
    it(`${tool} allows a relative source file in a .pi cwd`, () => {
      assert.equal(decide(tool, "src/index.ts", nested), "allow");
    });
    it(`${tool} blocks a relative auth.json in a .pi cwd`, () => {
      assert.equal(decide(tool, "auth.json", nested), "block");
    });
  }

  const parent = ctx({ cwd: "/home/user" });
  for (const tool of TOOLS) {
    it(`${tool} blocks the .pi settings of a parent cwd reached by file URL`, () => {
      assert.equal(decide(tool, "file:///home/user/%2Epi/agent/settings.json", parent), "block");
    });
  }

  const piRoot = ctx({ cwd: "/home/user/.pi" });
  for (const tool of TOOLS) {
    it(`${tool} blocks agent/auth.json relative to a cwd that is exactly .pi`, () => {
      assert.equal(decide(tool, "agent/auth.json", piRoot), "block");
    });
  }
});