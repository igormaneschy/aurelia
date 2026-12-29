package bridge

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestEnsureBridgeInstallProbe exercises the daemon-side bridge install path
// against the real npm registry: a fresh install, drift repair, the stale
// source-hash rebuild, and two upgrades from a previous release's on-disk state.
//
// WHY opt-in: it downloads the PI SDK tree (hundreds of MB) into temp dirs,
// which is unacceptable in the default suite. Run it before promoting a PI SDK
// or protobufjs override bump, or after changing the package template:
//
//	AURELIA_BRIDGE_INSTALL_PROBE=1 go test ./internal/bridge/ -run TestEnsureBridgeInstallProbe -v -timeout 15m
func TestEnsureBridgeInstallProbe(t *testing.T) {
	if os.Getenv("AURELIA_BRIDGE_INSTALL_PROBE") != "1" {
		t.Skip("set AURELIA_BRIDGE_INSTALL_PROBE=1 to run the npm install probe")
	}
	if testing.Short() {
		t.Skip("install probe skipped in short mode")
	}
	isolateProbeHome(t)

	t.Run("fresh install, drift repair and stale hash", probeFreshAndRepair)
	t.Run("upgrade from v0.73.3 (pi 1.11.0, protobufjs 7.6.5)", func(t *testing.T) {
		probeUpgrade(t, renderProbeManifest("1.11.0", "7.6.5"), "1.11.0", "7.6.5")
	})
	t.Run("upgrade of the protobufjs override only", func(t *testing.T) {
		probeUpgrade(t, renderProbeManifest(piSDKVersion, "7.6.5"), piSDKVersion, "7.6.5")
	})
}

// isolateProbeHome points HOME at a fresh temp dir so the probe cannot touch
// the developer's ~/.aurelia. npm's cache stays at the real one, so registry
// metadata is not downloaded again on every run.
func isolateProbeHome(t *testing.T) {
	t.Helper()
	realHome, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("resolve home directory: %v", err)
	}
	t.Setenv("npm_config_cache", filepath.Join(realHome, ".npm"))
	t.Setenv("HOME", t.TempDir())
}

// renderProbeManifest renders the installed manifest for a PI SDK version and
// protobufjs override, the way a release's template does. The v0.73.3 template
// (c3de583) differs from the current one only in the protobufjs override, so
// renderProbeManifest("1.11.0", "7.6.5") is that release's manifest.
func renderProbeManifest(sdk, protobuf string) string {
	m := strings.ReplaceAll(bridgePackageJSONTemplate, piSDKVersionPlaceholder, sdk)
	return strings.Replace(m, `"protobufjs": "7.6.6"`, `"protobufjs": "`+protobuf+`"`, 1)
}

// probeFreshAndRepair covers a clean install, repair of a tree whose files
// disagree with the hidden lockfile, and the rebuild after a lost source hash.
func probeFreshAndRepair(t *testing.T) {
	dir := t.TempDir()
	if _, err := EnsureBridge(dir, nil); err != nil {
		t.Fatalf("fresh EnsureBridge: %v", err)
	}
	assertInstalled(t, dir, piSDKVersion, "7.6.6")

	// Rewriting one manifest behind npm's back reproduces a half-finished
	// install: real files older than the hidden lockfile claims.
	stale := filepath.Join(dir, "node_modules", piSDKPackages[1], "package.json")
	if err := os.WriteFile(stale, []byte(`{"name":"stale","version":"0.82.1"}`), 0600); err != nil {
		t.Fatalf("write stale manifest: %v", err)
	}
	if len(sdkVersionDrift(dir)) == 0 {
		t.Fatal("expected drift after rewriting the manifest")
	}
	if _, err := EnsureBridge(dir, nil); err != nil {
		t.Fatalf("drift-repair EnsureBridge: %v", err)
	}
	if drift := sdkVersionDrift(dir); len(drift) != 0 {
		t.Fatalf("drift not repaired: %+v", drift)
	}

	if err := os.Remove(sourceHashPath(dir)); err != nil {
		t.Fatalf("remove source hash: %v", err)
	}
	if _, err := EnsureBridge(dir, nil); err != nil {
		t.Fatalf("stale-hash EnsureBridge: %v", err)
	}
	if !isSourceHashCurrent(dir) {
		t.Fatal("source hash was not refreshed by the rebuild")
	}
}

// probeUpgrade reproduces the state a previous release leaves on disk
// (node_modules, package-lock.json, hidden lockfile, bundle, source hash) and
// checks that the current EnsureBridge converges it in place. Nothing is
// deleted first, unlike the earlier probe, which wiped the tree.
func probeUpgrade(t *testing.T, previous, prevPI, prevProto string) {
	dir := t.TempDir()
	installManifest(t, dir, previous)
	assertInstalled(t, dir, prevPI, prevProto)
	previousHash := writePreviousBuild(t, dir, previous)
	if _, err := EnsureBridge(dir, nil); err != nil {
		t.Fatalf("upgrade EnsureBridge: %v", err)
	}
	assertInstalled(t, dir, piSDKVersion, "7.6.6")
	assertBundleRebuilt(t, dir)
	assertSourceHashChanged(t, dir, previousHash)
}

// assertBundleRebuilt fails if bundle.js still holds the previous placeholder
// or lacks the createRequire banner that the generated bundle carries.
func assertBundleRebuilt(t *testing.T, dir string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "bundle.js"))
	if err != nil {
		t.Fatalf("read bundle.js: %v", err)
	}
	if string(raw) == previousBundleMarker {
		t.Fatal("bundle.js still holds the previous placeholder")
	}
	if !strings.Contains(string(raw), "createRequire") {
		t.Fatal("bundle.js does not carry the createRequire banner of the generated bundle")
	}
}

// assertSourceHashChanged fails unless .source-hash differs from the hash the
// previous release wrote and matches the current template.
func assertSourceHashChanged(t *testing.T, dir, previousHash string) {
	t.Helper()
	raw, err := os.ReadFile(sourceHashPath(dir))
	if err != nil {
		t.Fatalf("read source hash: %v", err)
	}
	if string(raw) == previousHash {
		t.Fatal("source hash still holds the previous release's hash")
	}
	if !isSourceHashCurrent(dir) {
		t.Fatal("source hash does not match the current template")
	}
}

// installManifest installs manifest in dir with the daemon's npm command, as a
// previous release did.
func installManifest(t *testing.T, dir, manifest string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(manifest), 0600); err != nil {
		t.Fatalf("write previous manifest: %v", err)
	}
	cmd := exec.Command("npm", "install", "--production", "--no-optional")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("previous npm install: %v\n%s", err, out)
	}
}

// writePreviousBuild leaves a bundle and a source hash computed from the
// previous release's manifest, so the current template reads as stale. It
// returns the hash it wrote.
func writePreviousBuild(t *testing.T, dir, manifest string) string {
	t.Helper()
	h := sha256.New()
	_, _ = h.Write(EmbeddedBridgeTS)
	_, _ = h.Write([]byte(manifest))
	hash := fmt.Sprintf("%x", h.Sum(nil))
	if err := os.WriteFile(filepath.Join(dir, "bundle.js"), []byte(previousBundleMarker), 0600); err != nil {
		t.Fatalf("write previous bundle: %v", err)
	}
	if err := os.WriteFile(sourceHashPath(dir), []byte(hash), 0600); err != nil {
		t.Fatalf("write previous source hash: %v", err)
	}
	return hash
}

// assertInstalled fails unless both PI SDK packages the daemon pins are present,
// every @earendil-works/* copy in the tree is at piVersion (nested copies
// included), and every protobufjs copy is at protoVersion. The @earendil-works
// packages are lockstep in 1.11.0 and 1.12.0 (top level, bridge/package-lock.json
// at c3de583 and HEAD), so no per-package exception is needed.
func assertInstalled(t *testing.T, dir, piVersion, protoVersion string) {
	t.Helper()
	found := installedVersions(t, dir)
	for _, pkg := range piSDKPackages {
		requireCopies(t, pkg, found[pkg], piVersion)
	}
	for name, copies := range found {
		if strings.HasPrefix(name, piScope) {
			requireCopies(t, name, copies, piVersion)
		}
	}
	requireCopies(t, "protobufjs", found["protobufjs"], protoVersion)
}

// requireCopies fails when a package has no copy or a copy at another version.
// Each entry is "path@version". On success it logs the copy count for evidence.
func requireCopies(t *testing.T, name string, copies []string, want string) {
	t.Helper()
	if len(copies) == 0 {
		t.Fatalf("%s is not installed", name)
	}
	for _, c := range copies {
		if !strings.HasSuffix(c, "@"+want) {
			t.Fatalf("%s is not at %s everywhere in the tree: %s", name, want, c)
		}
	}
	t.Logf("%s: %d copies, all at %s", name, len(copies), want)
}

// installedVersions maps each watched package to "path@version" for every
// copy under node_modules.
func installedVersions(t *testing.T, dir string) map[string][]string {
	t.Helper()
	found := map[string][]string{}
	err := filepath.WalkDir(filepath.Join(dir, "node_modules"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || d.Name() != "package.json" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var m struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		if watchedProbePackage(m.Name) {
			found[m.Name] = append(found[m.Name], path+"@"+m.Version)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk node_modules: %v", err)
	}
	return found
}

// watchedProbePackage reports whether a package's installed copies are checked:
// every @earendil-works/* package and protobufjs.
func watchedProbePackage(name string) bool {
	return name == "protobufjs" || strings.HasPrefix(name, piScope)
}

// piScope is the npm scope of every PI SDK package.
const piScope = "@earendil-works/"

// previousBundleMarker is the placeholder bundle a previous release leaves in
// place for the probe's upgrade stages.
const previousBundleMarker = "// previous release bundle\n"
