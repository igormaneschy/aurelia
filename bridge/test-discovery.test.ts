import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

// The bridge test files are registered by hand in the test script of bridge/package.json (the runner
// is an explicit list, not a glob). This guard fails when a top-level *.test.ts is not registered,
// and when a registered file does not exist. It never compares against a fixed count.

// discoveredTests lists the top-level *.test.ts regular files of dir. Subfolders (node_modules) are not read.
export function discoveredTests(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true })
    .filter((entry) => entry.isFile() && entry.name.endsWith(".test.ts"))
    .map((entry) => entry.name)
    .sort();
}

// listedTests returns the *.test.ts tokens of the package.json test script.
export function listedTests(packageJson: string): string[] {
  const script = (JSON.parse(packageJson) as { scripts: { test: string } }).scripts.test;
  return script.split(/\s+/).filter((token) => token.endsWith(".test.ts")).sort();
}

// unregisteredTests returns the discovered files that the script does not list.
export function unregisteredTests(discovered: string[], listed: string[]): string[] {
  return discovered.filter((name) => !listed.includes(name));
}

const bridgeDir = dirname(fileURLToPath(import.meta.url));

describe("test discovery", () => {
  it("registers every top-level test file in the test script", () => {
    const packageJson = readFileSync(join(bridgeDir, "package.json"), "utf8");
    const discovered = discoveredTests(bridgeDir);
    const listed = listedTests(packageJson);
    const missing = unregisteredTests(discovered, listed);
    assert.deepEqual(missing, [], `not registered in bridge/package.json test script: ${missing.join(", ")}`);
    const absent = unregisteredTests(listed, discovered);
    assert.deepEqual(absent, [], `listed in the test script but missing on disk: ${absent.join(", ")}`);
  });

  it("reports exactly the file omitted from a synthetic suite", () => {
    const dir = mkdtempSync(join(tmpdir(), "bridge-discovery-"));
    try {
      writeFileSync(join(dir, "a.test.ts"), "");
      writeFileSync(join(dir, "b.test.ts"), "");
      const script = '{"scripts":{"test":"tsx --test --test-force-exit a.test.ts"}}';
      assert.deepEqual(unregisteredTests(discoveredTests(dir), listedTests(script)), ["b.test.ts"]);
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  });

  it("ignores test files inside node_modules and other subfolders", () => {
    const dir = mkdtempSync(join(tmpdir(), "bridge-discovery-"));
    try {
      writeFileSync(join(dir, "a.test.ts"), "");
      mkdirSync(join(dir, "node_modules", "pkg"), { recursive: true });
      writeFileSync(join(dir, "node_modules", "pkg", "x.test.ts"), "");
      mkdirSync(join(dir, "sub"));
      writeFileSync(join(dir, "sub", "y.test.ts"), "");
      assert.deepEqual(discoveredTests(dir), ["a.test.ts"]);
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  });

  it("names the A3 writer test when it is not registered", () => {
    const dir = mkdtempSync(join(tmpdir(), "bridge-discovery-"));
    try {
      writeFileSync(join(dir, "policy.test.ts"), "");
      writeFileSync(join(dir, "audit-summary-contract.test.ts"), "");
      const script = '{"scripts":{"test":"tsx --test --test-force-exit policy.test.ts"}}';
      assert.deepEqual(unregisteredTests(discoveredTests(dir), listedTests(script)), ["audit-summary-contract.test.ts"]);
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  });
});
