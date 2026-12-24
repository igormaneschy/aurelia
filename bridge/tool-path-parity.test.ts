import { describe, it } from "node:test";
import assert from "node:assert";
import { resolveToolPaths } from "./tool-path.ts";

type SdkPathUtils = {
  readCandidates: (path: string, cwd: string) => Array<{ absolutePath: string }>;
  resolveToCwd: (path: string, cwd: string) => string;
};

// The SDK's package exports only its root, so the path helpers load by file URL
// from the installed package. A changed or missing export fails the load.
async function loadSdkPathUtils(): Promise<SdkPathUtils> {
  const entry = import.meta.resolve("@earendil-works/pi-coding-agent");
  const mod: unknown = await import(new URL("./core/tools/path-utils.js", entry).href);
  const utils = mod as Partial<SdkPathUtils>;
  if (typeof utils.readCandidates !== "function" || typeof utils.resolveToCwd !== "function") {
    throw new Error("installed SDK no longer exports readCandidates/resolveToCwd");
  }
  return utils as SdkPathUtils;
}

const CWD = "/home/user/project";
const INPUTS = [
  "src/index.ts", "/etc/passwd", "~", "~/notes.md", "../x", "a\u00A0b.md", "photo 1\u202FPM.png",
  "photo 2 PM.png", "it's.pem", "it\u2019s.pem", "cafe\u0301.key", "caf\u00e9.key",
  "file:///etc/passwd", "file://localhost/home/user/project/%2Eenv", "file:///home/user/project/photo%201%E2%80%AFPM.png",
  "file:///home/user/project/.aurelia%2Fconfig/app.json", "file://%zz/x", "file://server/share/x",
  "FILE:///etc/passwd", "file:///a%2Fb/c%20d",
];

describe("tool-path mirrors the installed SDK", async () => {
  const sdk = await loadSdkPathUtils();

  for (const input of INPUTS) {
    it(`variants for ${JSON.stringify(input)} match readCandidates`, () => {
      let sdkPaths: string[] | undefined;
      try {
        sdkPaths = sdk.readCandidates(input, CWD).map((c) => c.absolutePath);
      } catch {
        sdkPaths = undefined;
      }
      const ours = resolveToolPaths(input, CWD, "variants");
      if (sdkPaths === undefined) {
        assert.ok("error" in ours, "SDK throws, so the policy must refuse this path");
        return;
      }
      assert.deepEqual("paths" in ours ? ours.paths : undefined, sdkPaths);
    });

    it(`single spelling for ${JSON.stringify(input)} matches resolveToCwd`, () => {
      let sdkPath: string | undefined;
      try {
        sdkPath = sdk.resolveToCwd(input, CWD);
      } catch {
        sdkPath = undefined;
      }
      const ours = resolveToolPaths(input, CWD, "single");
      if (sdkPath === undefined) {
        assert.ok("error" in ours, "SDK throws, so the policy must refuse this path");
        return;
      }
      assert.deepEqual("paths" in ours ? ours.paths : undefined, [sdkPath]);
    });
  }
});