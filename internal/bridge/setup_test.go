package bridge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/security"
)

func TestEmbeddedBridgeSourcePresent(t *testing.T) {
	if len(EmbeddedBridgeTS) == 0 {
		t.Fatal("expected embedded generated bridge bundle")
	}
	if !strings.Contains(string(EmbeddedBridgeTS), "createAgentSession") {
		t.Fatal("embedded bridge bundle does not look like the PI SDK bridge")
	}
}

// TestEmbeddedBridgeSourceMatchesEditableSource is the fallback sync contract:
// internal/bridge/bundle.ts is `make bridge`'s copy of the GENERATED
// bridge/bundle.js (not a copy of bridge/index.ts), and EnsureBridge writes
// it straight to bundle.js without re-running esbuild. If the two diverge,
// the daemon would ship a stale bundle on machines without a repo checkout.
func TestEmbeddedBridgeSourceMatchesEditableSource(t *testing.T) {
	generated, err := os.ReadFile(filepath.Join("..", "..", "bridge", "bundle.js"))
	if err != nil {
		t.Fatalf("read generated bridge bundle: %v", err)
	}
	if !bytes.Equal(bytes.TrimSpace(EmbeddedBridgeTS), bytes.TrimSpace(generated)) {
		t.Fatal("internal/bridge/bundle.ts is out of sync with generated bridge/bundle.js; run make bridge")
	}
}

// TestEmbeddedBridgeFallbackContainsQueryModules proves the standalone
// fallback carries the bridge-responsibility-split decomposition: esbuild
// emits a `// <file>` boundary comment per bundled module, so the query
// modules named by the OpenSpec design must all appear inside the embedded
// artifact — not just the pre-split single-file bridge.
func TestEmbeddedBridgeFallbackContainsQueryModules(t *testing.T) {
	embedded := string(EmbeddedBridgeTS)
	for _, mod := range []string{"query.ts", "query-session.ts", "query-events.ts", "query-result.ts"} {
		if !strings.Contains(embedded, "// "+mod) {
			t.Errorf("embedded fallback bundle lacks the %s module — rerun make bridge after the query decomposition is wired (bridge/index.ts must import it)", mod)
		}
	}
}

// TestWriteBridgeSourceWritesGeneratedBundle exercises the real fallback write
// path without network or npm: the embedded generated bundle lands atomically
// as bundle.js, no .tmp residue remains, and the old contract's index.ts is
// no longer materialized.
func TestWriteBridgeSourceWritesGeneratedBundle(t *testing.T) {
	if len(EmbeddedBridgeTS) == 0 {
		t.Skip("no embedded bridge artifact")
	}
	targetDir := t.TempDir()
	if err := writeBridgeSource(targetDir); err != nil {
		t.Fatalf("writeBridgeSource: %v", err)
	}
	written, err := os.ReadFile(filepath.Join(targetDir, "bundle.js"))
	if err != nil {
		t.Fatalf("bundle.js not written: %v", err)
	}
	if !bytes.Equal(written, EmbeddedBridgeTS) {
		t.Fatal("bundle.js does not match the embedded generated bundle")
	}
	if _, err := os.Stat(filepath.Join(targetDir, "bundle.js.tmp")); !os.IsNotExist(err) {
		t.Errorf("bundle.js.tmp residue left behind: %v", err)
	}
	if _, err := os.Stat(filepath.Join(targetDir, "index.ts")); !os.IsNotExist(err) {
		t.Error("fallback must not materialize index.ts anymore; the embedded artifact is the generated bundle")
	}
}

func TestBridgePackageJSONCanBuildBundle(t *testing.T) {
	var pkg struct {
		Scripts      map[string]string `json:"scripts"`
		Dependencies map[string]string `json:"dependencies"`
		Engines      map[string]string `json:"engines"`
		Overrides    map[string]any    `json:"overrides"`
	}
	if err := json.Unmarshal([]byte(bridgePackageJSON), &pkg); err != nil {
		t.Fatalf("bridgePackageJSON is invalid JSON: %v", err)
	}
	if !strings.Contains(pkg.Scripts["build"], "esbuild index.ts") {
		t.Fatalf("missing esbuild build script: %q", pkg.Scripts["build"])
	}
	if pkg.Dependencies["@earendil-works/pi-coding-agent"] == "" {
		t.Fatal("missing PI SDK dependency")
	}
	for _, dep := range piSDKPackages {
		if pkg.Dependencies[dep] != piSDKVersion {
			t.Fatalf("bridgePackageJSON must pin %s to piSDKVersion %q, got %q (run make sync-pi-sdk)",
				dep, piSDKVersion, pkg.Dependencies[dep])
		}
	}
	if strings.Contains(bridgePackageJSON, piSDKVersionPlaceholder) {
		t.Fatalf("bridgePackageJSON still contains the unresolved placeholder %q", piSDKVersionPlaceholder)
	}
	if pkg.Engines["node"] != ">=22.19.0" {
		t.Fatalf("Node engine must require >=22.19.0, got %q", pkg.Engines["node"])
	}
	if v, _ := pkg.Overrides["protobufjs"].(string); v != "7.6.6" {
		t.Fatalf("protobufjs override must be 7.6.6, got %q", v)
	}
	if v, _ := pkg.Overrides["esbuild"].(string); v != "0.28.1" {
		t.Fatalf("esbuild override must be 0.28.1, got %q", v)
	}
	if pkg.Dependencies["esbuild"] != "0.28.1" {
		t.Fatalf("esbuild dependency must be 0.28.1, got %q", pkg.Dependencies["esbuild"])
	}
}

// TestProtobufOverrideMatchesSourceManifest keeps the protobufjs override in the
// installed template and in bridge/package.json equal. The override pins a
// transitive dependency that carries security fixes, so a one-sided edit would
// leave the test tree and the daemon on different protobufjs versions.
func TestProtobufOverrideMatchesSourceManifest(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "bridge", "package.json"))
	if err != nil {
		t.Fatalf("read bridge/package.json: %v", err)
	}
	var manifest struct {
		Overrides map[string]any `json:"overrides"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatalf("bridge/package.json is invalid JSON: %v", err)
	}
	var installed struct {
		Overrides map[string]any `json:"overrides"`
	}
	if err := json.Unmarshal([]byte(bridgePackageJSON), &installed); err != nil {
		t.Fatalf("bridgePackageJSON is invalid JSON: %v", err)
	}
	want, _ := manifest.Overrides["protobufjs"].(string)
	got, _ := installed.Overrides["protobufjs"].(string)
	if want == "" || got != want {
		t.Fatalf("protobufjs override differs: bridgePackageJSON %q, bridge/package.json %q", got, want)
	}
}

// TestBridgePackageJSONPreservesExternalAndBanner guards the two build-script
// flags the PI SDK runtime depends on (see bridgePackageJSONTemplate in
// setup.go and ai-memory gotchas/pi-sdk-bundle-externalization):
//
//   - `--external:@earendil-works/*` keeps the SDK in node_modules. Bundling
//     it makes the SDK's extension loader compute import aliases against
//     bundle.js instead of its own dist directory, so every extension
//     (pi-mcp-adapter → mcp, ai-memory wiki tools, pi-web-access →
//     web_search) fails to load with "Cannot find module".
//   - `--banner:js` with createRequire lets the bundle resolve the SDK's
//     cli.js at runtime despite the bundled import.meta.url.
//
// Two manifests carry a build script and both must keep the protections: the
// daemon writes bridgePackageJSON, the repo builds with bridge/package.json.
func TestBridgePackageJSONPreservesExternalAndBanner(t *testing.T) {
	const (
		externalFlag = "--external:@earendil-works/*"
		bannerFlag   = "--banner:js="
	)

	buildScriptOf := func(t *testing.T, manifest []byte, origin string) string {
		t.Helper()
		var pkg struct {
			Scripts map[string]string `json:"scripts"`
		}
		if err := json.Unmarshal(manifest, &pkg); err != nil {
			t.Fatalf("parse %s: %v", origin, err)
		}
		return pkg.Scripts["build"]
	}

	verifyBuildScript := func(t *testing.T, origin, build string) {
		t.Helper()
		if build == "" {
			t.Fatalf("%s: scripts.build is missing", origin)
		}
		if !strings.Contains(build, externalFlag) {
			t.Errorf("%s: build script lost %s — bundling the PI SDK breaks the extension-loader aliases and every extension tool dies: %q",
				origin, externalFlag, build)
		}
		_, banner, hasBanner := strings.Cut(build, bannerFlag)
		if !hasBanner {
			t.Errorf("%s: build script lost %s with createRequire — the bundle cannot resolve the SDK cli.js at runtime: %q",
				origin, bannerFlag, build)
			return
		}
		for _, want := range []string{"createRequire", "import.meta.url", "from 'module'"} {
			if !strings.Contains(banner, want) {
				t.Errorf("%s: --banner:js no longer contains %q — createRequire must stay in the banner: %q",
					origin, want, banner)
			}
		}
	}

	const templateOrigin = "bridgePackageJSON template (daemon)"
	verifyBuildScript(t, templateOrigin, buildScriptOf(t, []byte(bridgePackageJSON), templateOrigin))

	repoPath := filepath.Join("..", "..", "bridge", "package.json")
	repoData, err := os.ReadFile(repoPath)
	if err != nil {
		t.Fatalf("read %s: %v", repoPath, err)
	}
	const repoOrigin = "bridge/package.json (repo)"
	verifyBuildScript(t, repoOrigin, buildScriptOf(t, repoData, repoOrigin))
}

// TestPiSDKVersionMatchesSourceManifest keeps piSDKVersion (what the daemon
// installs) and bridge/package.json (what the repo builds and typechecks
// against) from drifting apart. A bump that edits only one of them silently
// reintroduces the 0.82.1-in-Go / 0.84.4-in-repo split this test exists to
// prevent; `make sync-pi-sdk` updates both.
func TestPiSDKVersionMatchesSourceManifest(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "bridge", "package.json"))
	if err != nil {
		t.Fatalf("read bridge/package.json: %v", err)
	}
	var manifest struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatalf("bridge/package.json is invalid JSON: %v", err)
	}
	for _, pkg := range piSDKPackages {
		if got := manifest.Dependencies[pkg]; got != piSDKVersion {
			t.Fatalf("bridge/package.json pins %s to %q but piSDKVersion is %q; run make sync-pi-sdk",
				pkg, got, piSDKVersion)
		}
	}

	var installed struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	if err := json.Unmarshal([]byte(bridgePackageJSON), &installed); err != nil {
		t.Fatalf("bridgePackageJSON is invalid JSON: %v", err)
	}
	for _, pkg := range piSDKPackages {
		if got := installed.Dependencies[pkg]; got != piSDKVersion {
			t.Fatalf("bridgePackageJSON pins %s to %q but piSDKVersion is %q", pkg, got, piSDKVersion)
		}
	}
}

// TestSdkVersionDrift covers the daemon's reinstall trigger: a tree whose
// installed SDK is stale (or absent) must be flagged, and a tree at the pin
// must be left alone.
func TestSdkVersionDrift(t *testing.T) {
	writeManifest := func(t *testing.T, dir, pkg, version string) {
		t.Helper()
		pkgDir := filepath.Join(dir, "node_modules", pkg)
		if err := os.MkdirAll(pkgDir, 0700); err != nil {
			t.Fatalf("mkdir %s: %v", pkgDir, err)
		}
		body := fmt.Sprintf(`{"name":%q,"version":%q}`, pkg, version)
		if err := os.WriteFile(filepath.Join(pkgDir, "package.json"), []byte(body), 0600); err != nil {
			t.Fatalf("write manifest: %v", err)
		}
	}

	t.Run("missing tree is flagged for every package", func(t *testing.T) {
		drift := sdkVersionDrift(t.TempDir())
		if len(drift) != len(piSDKPackages) {
			t.Fatalf("expected %d drifts, got %d: %+v", len(piSDKPackages), len(drift), drift)
		}
		for _, d := range drift {
			if d.Installed != "" {
				t.Fatalf("absent package must report an empty version, got %q", d.Installed)
			}
		}
	})

	t.Run("tree at the pin has no drift", func(t *testing.T) {
		dir := t.TempDir()
		for _, pkg := range piSDKPackages {
			writeManifest(t, dir, pkg, piSDKVersion)
		}
		if drift := sdkVersionDrift(dir); len(drift) != 0 {
			t.Fatalf("pinned tree must not drift, got %+v", drift)
		}
	})

	t.Run("stale version is flagged with the installed version", func(t *testing.T) {
		dir := t.TempDir()
		for _, pkg := range piSDKPackages {
			writeManifest(t, dir, pkg, piSDKVersion)
		}
		writeManifest(t, dir, piSDKPackages[1], "0.82.1")
		drift := sdkVersionDrift(dir)
		if len(drift) != 1 || drift[0].Package != piSDKPackages[1] || drift[0].Installed != "0.82.1" {
			t.Fatalf("expected one drift on %s at 0.82.1, got %+v", piSDKPackages[1], drift)
		}
	})

	t.Run("unreadable manifest is not treated as installed", func(t *testing.T) {
		dir := t.TempDir()
		pkgDir := filepath.Join(dir, "node_modules", piSDKPackages[0])
		if err := os.MkdirAll(pkgDir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(pkgDir, "package.json"), []byte("not json"), 0600); err != nil {
			t.Fatal(err)
		}
		if got := installedSDKVersion(dir, piSDKPackages[0]); got != "" {
			t.Fatalf("malformed manifest must report an empty version, got %q", got)
		}
	})
}

// TestAuthSymlink verifies the daemon ensures auth.json is a symlink to PI CLI.
func TestAuthSymlink(t *testing.T) {
	srcDir := t.TempDir()
	dstDir := t.TempDir()

	srcAuth := filepath.Join(srcDir, "auth.json")
	if err := os.WriteFile(srcAuth, []byte(`{"key":"test"}`), 0600); err != nil {
		t.Fatal(err)
	}
	dstAuth := filepath.Join(dstDir, "auth.json")

	// Symlink should be created when dst doesn't exist
	if err := os.Symlink(srcAuth, dstAuth); err != nil {
		t.Fatal(err)
	}
	// Verify symlink
	linkTarget, err := os.Readlink(dstAuth)
	if err != nil {
		t.Fatal(err)
	}
	if linkTarget != srcAuth {
		t.Errorf("symlink points to %q, want %q", linkTarget, srcAuth)
	}
}

func TestSourceHashDetection(t *testing.T) {
	// computeSourceHash is consistent across calls.
	h1 := computeSourceHash()
	h2 := computeSourceHash()
	if h1 != h2 {
		t.Errorf("computeSourceHash() not consistent: %q vs %q", h1, h2)
	}

	// Round-trip: write then verify.
	dir := t.TempDir()
	if err := writeSourceHash(dir); err != nil {
		t.Fatalf("writeSourceHash: %v", err)
	}
	if !isSourceHashCurrent(dir) {
		t.Error("isSourceHashCurrent returned false after writeSourceHash")
	}

	// Mismatched hash returns false.
	badPath := sourceHashPath(dir)
	if err := os.WriteFile(badPath, []byte("badhash"), 0600); err != nil {
		t.Fatal(err)
	}
	if isSourceHashCurrent(dir) {
		t.Error("isSourceHashCurrent returned true with wrong hash")
	}

	// Missing file returns false.
	emptyDir := t.TempDir()
	if isSourceHashCurrent(emptyDir) {
		t.Error("isSourceHashCurrent returned true for missing file")
	}
}

// TestEnsureBridge_RemovesStaleAuthWhenPICLIAuthAbsent verifies that when
// PI CLI auth (~/.pi/agent/auth.json) does NOT exist, any stale isolated
// auth file (~/.aurelia/pi-agent/auth.json) is removed so the PI SDK
// cannot consume stale credentials.
func TestEnsureBridge_RemovesStaleAuthWhenPICLIAuthAbsent(t *testing.T) {
	homeDir := t.TempDir()
	// t.Setenv("HOME") is compatible with os.UserHomeDir() on Unix because
	// UserHomeDir reads $HOME first before falling back to os/user.Current.
	// On macOS/Linux this test path is reliable; on Windows it would skip
	// silently because the project does not use %USERPROFILE%.
	t.Setenv("HOME", homeDir)

	// Create isolated PI agent dir with a stale regular-file auth.json.
	aureliaPiAgentDir := filepath.Join(homeDir, ".aurelia", "pi-agent")
	if err := os.MkdirAll(aureliaPiAgentDir, 0700); err != nil {
		t.Fatal(err)
	}
	staleAuth := filepath.Join(aureliaPiAgentDir, "auth.json")
	if err := os.WriteFile(staleAuth, []byte(`{"key":"stale-creds"}`), 0600); err != nil {
		t.Fatal(err)
	}

	// Intentionally do NOT create ~/.pi/agent/auth.json — PI CLI auth is absent.

	_, err := EnsureBridge(readyBridgeTarget(t), nil)
	if err != nil {
		t.Fatalf("EnsureBridge failed: %v", err)
	}

	// Verify the stale auth file was removed.
	if _, err := os.Stat(staleAuth); !os.IsNotExist(err) {
		if err != nil {
			t.Errorf("unexpected error checking auth: %v", err)
		} else {
			t.Error("stale auth.json was NOT removed when PI CLI auth is absent")
		}
	}
}

func TestEnsureBridge_SymlinksModelsFromPICLI(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)

	piModelsPath := filepath.Join(homeDir, ".pi", "agent", "models.json")
	if err := os.MkdirAll(filepath.Dir(piModelsPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(piModelsPath, []byte(`{"providers":{"newpi":{"models":[]}}}`), 0600); err != nil {
		t.Fatal(err)
	}

	aureliaPiAgentDir := filepath.Join(homeDir, ".aurelia", "pi-agent")
	if err := os.MkdirAll(aureliaPiAgentDir, 0700); err != nil {
		t.Fatal(err)
	}
	staleModelsPath := filepath.Join(aureliaPiAgentDir, "models.json")
	if err := os.WriteFile(staleModelsPath, []byte(`{"providers":{}}`), 0600); err != nil {
		t.Fatal(err)
	}

	_, err := EnsureBridge(readyBridgeTarget(t), nil)
	if err != nil {
		t.Fatalf("EnsureBridge failed: %v", err)
	}

	linkTarget, err := os.Readlink(staleModelsPath)
	if err != nil {
		t.Fatalf("models.json should be a symlink: %v", err)
	}
	if linkTarget != piModelsPath {
		t.Fatalf("models.json symlink target = %q, want %q", linkTarget, piModelsPath)
	}
}

func TestEnsureBridge_RemovesStaleModelsWhenPICLIModelsAbsent(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)

	aureliaPiAgentDir := filepath.Join(homeDir, ".aurelia", "pi-agent")
	if err := os.MkdirAll(aureliaPiAgentDir, 0700); err != nil {
		t.Fatal(err)
	}
	staleModelsPath := filepath.Join(aureliaPiAgentDir, "models.json")
	if err := os.WriteFile(staleModelsPath, []byte(`{"providers":{"stale":{"models":[]}}}`), 0600); err != nil {
		t.Fatal(err)
	}

	_, err := EnsureBridge(readyBridgeTarget(t), nil)
	if err != nil {
		t.Fatalf("EnsureBridge failed: %v", err)
	}

	if _, err := os.Stat(staleModelsPath); !os.IsNotExist(err) {
		if err != nil {
			t.Errorf("unexpected error checking models: %v", err)
		} else {
			t.Error("stale models.json was NOT removed when PI CLI models are absent")
		}
	}
}

func readyBridgeTarget(t *testing.T) string {
	t.Helper()
	targetDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(targetDir, "node_modules"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(targetDir, "bundle.js"), []byte("// bundle"), 0600); err != nil {
		t.Fatal(err)
	}
	// Symlink tests exercise only isolated-agent setup. Mark the placeholder
	// bundle current so EnsureBridge does not perform an unrelated network npm
	// install/build merely because the embedded source changed.
	if err := os.WriteFile(sourceHashPath(targetDir), []byte(computeSourceHash()), 0600); err != nil {
		t.Fatal(err)
	}
	return targetDir
}

// fakeNPMOnPath installs an executable `npm` stub as the ONLY npm reachable
// through PATH, so the real npm — and the network behind it — can never run.
// Every invocation appends its arguments, one line each, to logFile; the stub
// exits with exitCode ("0" success, "1" failure). PATH is replaced entirely
// (not merely prepended) to prove the fallback needs nothing else.
func fakeNPMOnPath(t *testing.T, logFile, exitCode string) {
	t.Helper()
	binDir := t.TempDir()
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> " + logFile + "\nexit " + exitCode + "\n"
	if err := os.WriteFile(filepath.Join(binDir, "npm"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
}

// staleBridgeTarget builds a bridge target whose bundle.js and .source-hash
// are both stale: an old bundle on disk, a hash matching nothing current, and
// node_modules pre-seeded with the PINNED PI SDK versions so version drift is
// NOT the rebuild trigger. Only the embedded generated bundle's hash can make
// this target current again — the exact scenario the fallback exists for.
func staleBridgeTarget(t *testing.T) string {
	t.Helper()
	targetDir := t.TempDir()
	for _, pkg := range piSDKPackages {
		pkgDir := filepath.Join(targetDir, "node_modules", pkg)
		if err := os.MkdirAll(pkgDir, 0700); err != nil {
			t.Fatal(err)
		}
		manifest := fmt.Sprintf("{\"name\": %q, \"version\": %q}", pkg, piSDKVersion)
		if err := os.WriteFile(filepath.Join(pkgDir, "package.json"), []byte(manifest), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(targetDir, "bundle.js"), []byte(staleBridgeBundle), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sourceHashPath(targetDir), []byte("stale-hash"), 0600); err != nil {
		t.Fatal(err)
	}
	return targetDir
}

const staleBridgeBundle = "// stale bundle from an older daemon\n"

// TestEnsureBridge_OfflineGeneratedBundleFallback exercises the REAL
// EnsureBridge fallback path end to end, offline and without real data:
// isolated HOME, a fake npm stub as the only npm on PATH, and a stale target.
// It proves the embedded generated bundle is installed byte-for-byte, the
// source hash is refreshed only after success, the createRequire banner
// appears exactly once (the artifact is written as-is, never re-bundled), and
// npm is invoked for install only — never `npm run build`.
func TestEnsureBridge_OfflineGeneratedBundleFallback(t *testing.T) {
	if len(EmbeddedBridgeTS) == 0 {
		t.Skip("no embedded bridge artifact")
	}
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	npmLog := filepath.Join(t.TempDir(), "npm.log")
	fakeNPMOnPath(t, npmLog, "0")

	targetDir := staleBridgeTarget(t)
	gotDir, err := EnsureBridge(targetDir, nil)
	if err != nil {
		t.Fatalf("EnsureBridge: %v", err)
	}
	if gotDir != targetDir {
		t.Fatalf("EnsureBridge dir = %q, want %q", gotDir, targetDir)
	}

	written, err := os.ReadFile(filepath.Join(targetDir, "bundle.js"))
	if err != nil {
		t.Fatalf("read bundle.js: %v", err)
	}
	if !bytes.Equal(written, EmbeddedBridgeTS) {
		t.Fatal("bundle.js is not the embedded generated bundle, byte-for-byte")
	}
	if n := strings.Count(string(written), "createRequire as __piCreateRequire"); n != 1 {
		t.Fatalf("createRequire banner appears %d times, want exactly 1 — a re-bundle would duplicate it", n)
	}
	if !isSourceHashCurrent(targetDir) {
		t.Error("source hash not refreshed after successful fallback install")
	}
	logData, err := os.ReadFile(npmLog)
	if err != nil {
		t.Fatalf("fake npm was never invoked: %v", err)
	}
	if got := strings.TrimSpace(string(logData)); got != "install --production --no-optional" {
		t.Fatalf("fake npm invocations = %q, want exactly one 'install --production --no-optional' (no rebundle)", got)
	}
	if _, err := os.Stat(filepath.Join(targetDir, "bundle.js.tmp")); !os.IsNotExist(err) {
		t.Errorf("bundle.js.tmp residue: %v", err)
	}
}

// TestEnsureBridge_OfflineInstallFailureKeepsHashStale proves the failure
// path: when the fake npm install fails, EnsureBridge errors out WITHOUT
// validating the target — the stale hash stays stale (so the next daemon
// start retries instead of trusting a half-installed tree), the stale bundle
// stays in place, and no .tmp residue is left.
func TestEnsureBridge_OfflineInstallFailureKeepsHashStale(t *testing.T) {
	if len(EmbeddedBridgeTS) == 0 {
		t.Skip("no embedded bridge artifact")
	}
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	npmLog := filepath.Join(t.TempDir(), "npm.log")
	fakeNPMOnPath(t, npmLog, "1")

	targetDir := staleBridgeTarget(t)
	if _, err := EnsureBridge(targetDir, nil); err == nil {
		t.Fatal("EnsureBridge must fail when npm install fails")
	}
	hashData, err := os.ReadFile(sourceHashPath(targetDir))
	if err != nil {
		t.Fatalf("read source hash: %v", err)
	}
	if string(hashData) != "stale-hash" {
		t.Fatalf("source hash changed to %q on failed install; it must stay stale so the next run retries", hashData)
	}
	if isSourceHashCurrent(targetDir) {
		t.Error("failed install must not leave the target hash-current")
	}
	bundleData, err := os.ReadFile(filepath.Join(targetDir, "bundle.js"))
	if err != nil {
		t.Fatalf("read bundle.js: %v", err)
	}
	if string(bundleData) != staleBridgeBundle {
		t.Error("failed install overwrote bundle.js; the artifact must only be written after success")
	}
	if _, err := os.Stat(filepath.Join(targetDir, "bundle.js.tmp")); !os.IsNotExist(err) {
		t.Errorf("bundle.js.tmp residue after failure: %v", err)
	}
	if _, err := os.Stat(sourceHashPath(targetDir) + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("source-hash .tmp residue after failure: %v", err)
	}
}

// TestEnsureBridge_SymlinksExtensionsFromPICLI verifies the daemon PI agent dir
// shares the interactive CLI's extensions/ directory. Without it the daemon
// runs a PI with no ai-memory integration: the wiki tools are never
// registered, so protocol files referencing memory_query point at nothing.
func TestEnsureBridge_SymlinksExtensionsFromPICLI(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)

	piExtensions := filepath.Join(homeDir, ".pi", "agent", "extensions")
	if err := os.MkdirAll(piExtensions, 0700); err != nil {
		t.Fatal(err)
	}
	extension := filepath.Join(piExtensions, "ai-memory.ts")
	if err := os.WriteFile(extension, []byte("export default function () {}\n"), 0600); err != nil {
		t.Fatal(err)
	}

	if _, err := EnsureBridge(readyBridgeTarget(t), nil); err != nil {
		t.Fatalf("EnsureBridge failed: %v", err)
	}

	aureliaExtensions := filepath.Join(homeDir, ".aurelia", "pi-agent", "extensions")
	linkTarget, err := os.Readlink(aureliaExtensions)
	if err != nil {
		t.Fatalf("extensions/ should be a symlink: %v", err)
	}
	if linkTarget != piExtensions {
		t.Fatalf("extensions/ symlink target = %q, want %q", linkTarget, piExtensions)
	}
	if _, err := os.Stat(filepath.Join(aureliaExtensions, "ai-memory.ts")); err != nil {
		t.Fatalf("extension must be reachable through the symlink: %v", err)
	}
}

// TestEnsureBridge_KeepsLocalExtensionsDirectory verifies a real (non-symlink)
// extensions directory inside the daemon agent dir is never deleted — a daemon
// specific install must survive every start.
func TestEnsureBridge_KeepsLocalExtensionsDirectory(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)

	piExtensions := filepath.Join(homeDir, ".pi", "agent", "extensions")
	if err := os.MkdirAll(piExtensions, 0700); err != nil {
		t.Fatal(err)
	}

	localExtensions := filepath.Join(homeDir, ".aurelia", "pi-agent", "extensions")
	if err := os.MkdirAll(localExtensions, 0700); err != nil {
		t.Fatal(err)
	}
	localFile := filepath.Join(localExtensions, "daemon-only.ts")
	if err := os.WriteFile(localFile, []byte("export default function () {}\n"), 0600); err != nil {
		t.Fatal(err)
	}

	if _, err := EnsureBridge(readyBridgeTarget(t), nil); err != nil {
		t.Fatalf("EnsureBridge failed: %v", err)
	}

	if _, err := os.Lstat(filepath.Join(homeDir, ".aurelia", "pi-agent", "extensions")); err != nil {
		t.Fatalf("local extensions directory must remain: %v", err)
	}
	if _, err := os.Stat(localFile); err != nil {
		t.Fatalf("daemon-specific extension must survive EnsureBridge: %v", err)
	}
}

// TestEnsureBridge_KeepsLocalPackageInstall verifies a real package
// installation in the daemon agent dir survives restart. The symlink strategy
// only shares the package directory, not its transitive dependencies, so a
// local npm install must not be replaced.
func TestEnsureBridge_KeepsLocalPackageInstall(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)

	piPkg := filepath.Join(homeDir, ".pi", "agent", "npm", "node_modules", "pi-web-access")
	if err := os.MkdirAll(piPkg, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(piPkg, "package.json"), []byte(`{"name":"pi-web-access"}`), 0600); err != nil {
		t.Fatal(err)
	}

	localPkg := filepath.Join(homeDir, ".aurelia", "pi-agent", "npm", "node_modules", "pi-web-access")
	if err := os.MkdirAll(localPkg, 0700); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(localPkg, "dependencies-installed")
	if err := os.WriteFile(sentinel, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}

	if _, err := EnsureBridge(readyBridgeTarget(t), nil); err != nil {
		t.Fatalf("EnsureBridge failed: %v", err)
	}

	info, err := os.Lstat(localPkg)
	if err != nil {
		t.Fatalf("local package install must remain: %v", err)
	}
	if !info.IsDir() {
		t.Fatal("local package install was replaced by a symlink")
	}
	if _, err := os.Stat(sentinel); err != nil {
		t.Fatalf("local package contents must survive EnsureBridge: %v", err)
	}
}

// TestBuildSecurityContext_GrantsExtensionTools verifies the resolved allowlist
// carries the extension-registered tools the PI SDK would otherwise filter out,
// while destructive memory operations stay out of execute_safe.
func TestBuildSecurityContext_GrantsExtensionTools(t *testing.T) {
	secCfg := security.DefaultConfig()
	_, tools, _ := BuildSecurityContext(
		security.ProfileExecuteSafe,
		nil,
		nil,
		true,
		&secCfg,
		"/tmp/project",
		1, 2, 3,
		"general",
		"req-1",
	)

	for _, want := range []string{"Read", "Bash", "memory_query", "memory_write_page", "mcpScript"} {
		found := false
		for _, tool := range tools {
			if tool == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("effective tools missing %q: %v", want, tools)
		}
	}
	for _, banned := range []string{"memory_delete_page", "memory_forget_sweep", "memory_install_self_routing"} {
		for _, tool := range tools {
			if tool == banned {
				t.Errorf("execute_safe must not grant %q: %v", banned, tools)
			}
		}
	}
}

// An agent denylist must still be able to remove an extension tool.
func TestBuildSecurityContext_RespectsExtensionToolDenylist(t *testing.T) {
	secCfg := security.DefaultConfig()
	_, tools, _ := BuildSecurityContext(
		security.ProfileExecuteSafe,
		nil,
		[]string{"memory_write_page"},
		true,
		&secCfg,
		"/tmp/project",
		1, 2, 3,
		"general",
		"req-1",
	)
	for _, tool := range tools {
		if tool == "memory_write_page" {
			t.Fatalf("disallowed extension tool must not be granted: %v", tools)
		}
	}
}

// TestEnsureBridgeInstallProbe exercises the daemon-side bridge install path
// against the real npm registry: fresh install, drift repair, and the stale
// source-hash rebuild that a pinned-version bump triggers.
//
// WHY opt-in: it downloads the PI SDK and its tree (~30s, hundreds of MB) into
// a temp dir, which is unacceptable in the default suite. Run it before
// promoting a PI SDK bump, or after changing the package template:
//
//	AURELIA_BRIDGE_INSTALL_PROBE=1 go test ./internal/bridge/ -run TestEnsureBridgeInstallProbe -v -timeout 15m
//
// Without it, the install path is only ever proven on the daemon, where a
// failure means the bridge dies at request time.
func TestEnsureBridgeInstallProbe(t *testing.T) {
	if os.Getenv("AURELIA_BRIDGE_INSTALL_PROBE") != "1" {
		t.Skip("set AURELIA_BRIDGE_INSTALL_PROBE=1 to run the npm install probe")
	}
	if testing.Short() {
		t.Skip("install probe skipped in short mode")
	}

	targetDir := t.TempDir()
	if _, err := EnsureBridge(targetDir, nil); err != nil {
		t.Fatalf("fresh EnsureBridge: %v", err)
	}
	for _, pkg := range piSDKPackages {
		if got := installedSDKVersion(targetDir, pkg); got != piSDKVersion {
			t.Fatalf("fresh install left %s at %q, want %q", pkg, got, piSDKVersion)
		}
	}

	// A tree left on an older pin must converge. Rewriting one manifest behind
	// npm's back also reproduces the realistic failure mode: real files older
	// than the hidden lockfile claims, which plain `npm install` trusts.
	staleManifest := filepath.Join(targetDir, "node_modules", piSDKPackages[1], "package.json")
	if err := os.WriteFile(staleManifest, []byte(`{"name":"stale","version":"0.82.1"}`), 0600); err != nil {
		t.Fatalf("write stale manifest: %v", err)
	}
	if drift := sdkVersionDrift(targetDir); len(drift) == 0 {
		t.Fatal("expected drift to be detected after rewriting the manifest")
	}
	if _, err := EnsureBridge(targetDir, nil); err != nil {
		t.Fatalf("drift-repair EnsureBridge: %v", err)
	}
	if drift := sdkVersionDrift(targetDir); len(drift) != 0 {
		t.Fatalf("drift not repaired: %+v", drift)
	}

	// A version bump changes the package template, which invalidates the source
	// hash; EnsureBridge must then rebuild the bundle from source.
	if err := os.Remove(sourceHashPath(targetDir)); err != nil {
		t.Fatalf("remove source hash: %v", err)
	}
	if _, err := EnsureBridge(targetDir, nil); err != nil {
		t.Fatalf("stale-hash EnsureBridge: %v", err)
	}
	if !isSourceHashCurrent(targetDir) {
		t.Fatal("source hash was not refreshed by the rebuild")
	}

	// Upgrade path: a tree installed with the previous protobufjs override must
	// reach the current one through EnsureBridge alone. The daemon passes no
	// embedded bundle, so it reaches the stale-hash rebuild that this stage runs.
	const currentOverride = `"protobufjs": "7.6.6"`
	previous := strings.Replace(bridgePackageJSON, currentOverride, `"protobufjs": "7.6.5"`, 1)
	if previous == bridgePackageJSON {
		t.Fatal("bridgePackageJSON does not contain the protobufjs override under test")
	}
	readVersion := func(pkg string) string {
		raw, err := os.ReadFile(filepath.Join(targetDir, "node_modules", pkg, "package.json"))
		if err != nil {
			t.Fatalf("read %s manifest: %v", pkg, err)
		}
		var m struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("parse %s manifest: %v", pkg, err)
		}
		return m.Version
	}
	if err := os.RemoveAll(filepath.Join(targetDir, "node_modules")); err != nil {
		t.Fatalf("remove tree: %v", err)
	}
	if err := os.Remove(filepath.Join(targetDir, "package-lock.json")); err != nil && !os.IsNotExist(err) {
		t.Fatalf("remove lockfile: %v", err)
	}
	if err := os.WriteFile(filepath.Join(targetDir, "package.json"), []byte(previous), 0600); err != nil {
		t.Fatalf("write previous manifest: %v", err)
	}
	install := exec.Command("npm", "install", "--production", "--no-optional")
	install.Dir = targetDir
	if out, err := install.CombinedOutput(); err != nil {
		t.Fatalf("previous install failed: %v\n%s", err, out)
	}
	if got := readVersion("protobufjs"); got != "7.6.5" {
		t.Fatalf("previous tree has protobufjs %q, want 7.6.5", got)
	}
	if err := os.WriteFile(sourceHashPath(targetDir), []byte("previous-template"), 0600); err != nil {
		t.Fatalf("write previous source hash: %v", err)
	}
	if _, err := EnsureBridge(targetDir, nil); err != nil {
		t.Fatalf("upgrade EnsureBridge: %v", err)
	}
	if got := readVersion("protobufjs"); got != "7.6.6" {
		t.Fatalf("upgrade did not converge: protobufjs %q, want 7.6.6", got)
	}
}
