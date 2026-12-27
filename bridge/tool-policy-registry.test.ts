import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { createCodingTools, createReadOnlyTools } from "@earendil-works/pi-coding-agent";
import { classOf } from "./tool-policy-map.ts";

const fixture = fileURLToPath(new URL("./testdata/extension-tools.json", import.meta.url));

describe("every tool the bridge can expose has a policy class", () => {
  it("covers the real SDK coding and read-only tools", () => {
    const root = mkdtempSync(join(tmpdir(), "policy-registry-"));
    try {
      const names = [...createCodingTools(root), ...createReadOnlyTools(root)].map((tool) => tool.name);
      assert.ok(names.length > 0);
      for (const name of names) {
        assert.notEqual(classOf(name), "unlisted", `SDK tool ${name} has no policy entry`);
      }
    } finally {
      rmSync(root, { recursive: true, force: true });
    }
  });

  it("covers the extension tool names granted by the Go profiles", () => {
    const names: string[] = JSON.parse(readFileSync(fixture, "utf8"));
    for (const name of names) {
      assert.notEqual(classOf(name), "unlisted", `extension tool ${name} has no policy entry`);
    }
  });
});
