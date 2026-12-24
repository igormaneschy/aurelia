import { after, describe, it } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { homedir, tmpdir } from "node:os";
import { join } from "node:path";
import { DEFAULT_SENSITIVE_PATTERNS, evaluateToolPolicy, type SecurityContext } from "./index.ts";

// Gaps from the tool-policy change, one regression test each. Temp files only;
// nothing is written under the real home directory.

const root = mkdtempSync(join(tmpdir(), "policy-gaps-"));
const cwd = join(root, "project");
mkdirSync(cwd, { recursive: true });
after(() => rmSync(root, { recursive: true, force: true }));

function sec(overrides: Partial<SecurityContext> = {}): SecurityContext {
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

function decide(tool: string, input: Record<string, unknown>, overrides: Partial<SecurityContext> = {}) {
  return evaluateToolPolicy(tool, input, sec(overrides), undefined, true);
}

describe("policy gaps closed by the tool-policy change", () => {
  it("matches credential names case-insensitively (CONFIG.json)", () => {
    assert.equal(decide("Read", { path: join(cwd, "CONFIG.json") }).decision, "block");
  });

  it("treats a sensitive directory itself as sensitive for Grep", () => {
    assert.equal(decide("Grep", { path: join(root, ".ssh") }).decision, "block");
  });

  it("judges an empty Grep path as cwd, which stays allowed", () => {
    assert.equal(decide("Grep", {}).decision, "allow");
  });

  it("honours a ~ entry in allowed_outside_cwd", () => {
    const entry = "~/policy-gap-allowed";
    const target = join(homedir(), "policy-gap-allowed", "notes.txt");
    assert.equal(decide("Read", { path: target }, { allowed_outside_cwd: [entry] }).decision, "allow");
    assert.equal(decide("Read", { path: target }).decision, "block");
  });

  it("blocks an in-cwd symlink that points into a credential directory", () => {
    const secretDir = join(root, ".ssh");
    mkdirSync(secretDir, { recursive: true });
    writeFileSync(join(secretDir, "id_rsa"), "dummy\n");
    symlinkSync(secretDir, join(cwd, "link"));
    assert.equal(decide("Read", { path: join(cwd, "link", "id_rsa") }).decision, "block");
  });

  it("maps fetch_content to the URL guard and blocks shared address space", () => {
    assert.equal(decide("fetch_content", { url: "http://100.64.1.1/" }).decision, "block");
    assert.equal(decide("fetch_content", { url: "http://127.0.0.1/" }).decision, "block");
    assert.equal(decide("fetch_content", { url: "https://example.com/docs" }).decision, "allow");
  });

  it("blocks the IPv6 link-local range fe80::/10", () => {
    assert.equal(decide("fetch_content", { url: "http://[fe80::1]/" }).decision, "block");
    assert.equal(decide("fetch_content", { url: "http://[febf::1]/" }).decision, "block");
  });
});
