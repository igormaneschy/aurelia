package ciworkflow

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type scopeResult struct {
	Version   int             `json:"version"`
	Mode      string          `json:"mode"`
	Selection map[string]bool `json:"selection"`
	Reasons   []string        `json:"reasons"`
}

var allScopeJobs = []string{"lint", "security", "test-build", "bridge-typecheck", "desktop-rune", "tui"}

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	root := filepath.Clean(filepath.Join(wd, "..", ".."))
	if _, err := os.Stat(filepath.Join(root, ".github", "scripts")); err != nil {
		t.Fatalf("locate repo root from %s: %v", wd, err)
	}
	return root
}

func isRunnerEnvKey(key string) bool {
	if strings.HasPrefix(key, "GITHUB_") {
		return true
	}
	switch key {
	case "PR_BASE_SHA", "PR_HEAD_SHA", "PUSH_BEFORE_SHA", "PUSH_AFTER_SHA", "NEEDS_JSON", "SELECTION_JSON":
		return true
	default:
		return false
	}
}

func sanitizedCommandEnv(overrides []string) []string {
	overrideByKey := make(map[string]string, len(overrides))
	order := make([]string, 0, len(overrides))
	for _, item := range overrides {
		key := item
		if idx := strings.IndexByte(item, '='); idx >= 0 {
			key = item[:idx]
		}
		if _, seen := overrideByKey[key]; !seen {
			order = append(order, key)
		}
		overrideByKey[key] = item
	}
	env := make([]string, 0, len(os.Environ()))
	for _, item := range os.Environ() {
		key := item
		if idx := strings.IndexByte(item, '='); idx >= 0 {
			key = item[:idx]
		}
		if _, overridden := overrideByKey[key]; overridden {
			continue
		}
		if isRunnerEnvKey(key) {
			continue
		}
		env = append(env, item)
	}
	for _, key := range order {
		env = append(env, overrideByKey[key])
	}
	return env
}

func runCommandInput(t *testing.T, cwd string, env []string, stdin []byte, name string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(name, args...)
	if cwd != "" {
		cmd.Dir = cwd
	}
	cmd.Env = sanitizedCommandEnv(env)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("run %s %v: %v", name, args, err)
		}
		code = exitErr.ExitCode()
	}
	return stdout.String(), stderr.String(), code
}

func runCommand(t *testing.T, cwd string, env []string, name string, args ...string) (string, string, int) {
	t.Helper()
	return runCommandInput(t, cwd, env, nil, name, args...)
}

func runPythonScriptInput(t *testing.T, cwd, script string, env []string, stdin []byte, args ...string) (string, string, int) {
	t.Helper()
	scriptPath := filepath.Join(repoRoot(t), ".github", "scripts", script)
	fullArgs := append([]string{scriptPath}, args...)
	return runCommandInput(t, cwd, env, stdin, "python3", fullArgs...)
}

func runPythonScript(t *testing.T, cwd, script string, env []string, args ...string) (string, string, int) {
	t.Helper()
	return runPythonScriptInput(t, cwd, script, env, nil, args...)
}

func parseScopeResult(t *testing.T, stdout string) (scopeResult, string) {
	t.Helper()
	var res scopeResult
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("selector output is not valid JSON: %v\n%s", err, stdout)
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(stdout), &raw); err != nil {
		t.Fatalf("selector output is not a JSON object: %v", err)
	}
	allowed := map[string]bool{"version": true, "mode": true, "selection": true, "reasons": true}
	for key := range raw {
		if !allowed[key] {
			t.Fatalf("unexpected selector output key %q in %s", key, stdout)
		}
	}
	if res.Version != 1 {
		t.Fatalf("selector version = %d, want 1", res.Version)
	}
	if res.Mode != "full" && res.Mode != "selected" {
		t.Fatalf("selector mode = %q, want full or selected", res.Mode)
	}
	if len(res.Selection) != len(allScopeJobs) {
		t.Fatalf("selector selection has %d keys, want %d: %v", len(res.Selection), len(allScopeJobs), res.Selection)
	}
	for _, job := range allScopeJobs {
		if _, ok := res.Selection[job]; !ok {
			t.Fatalf("selector selection missing logical job %q", job)
		}
	}
	lower := strings.ToLower(stdout)
	for _, forbidden := range []string{"matrix", "tui-linux", "tui-darwin", "expected_tui", "tui_targets", "expectation"} {
		if strings.Contains(lower, forbidden) {
			t.Fatalf("selector output contains forbidden observation token %q: %s", forbidden, stdout)
		}
	}
	return res, stdout
}

func runScopeFixtureWithEnv(t *testing.T, fixture []byte, env []string, extraArgs ...string) (scopeResult, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "name-status")
	if err := os.WriteFile(path, fixture, 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	args := append([]string{"--files-from", path}, extraArgs...)
	out, errOut, code := runPythonScript(t, "", "ci_scope.py", env, args...)
	if code != 0 {
		t.Fatalf("ci_scope.py failed: exit=%d stderr=%s stdout=%s", code, errOut, out)
	}
	return parseScopeResult(t, out)
}

func runScopeFixture(t *testing.T, fixture []byte, extraArgs ...string) (scopeResult, string) {
	t.Helper()
	return runScopeFixtureWithEnv(t, fixture, nil, extraArgs...)
}

func runScopeStdinFixtureWithEnv(t *testing.T, fixture []byte, env []string, extraArgs ...string) (scopeResult, string) {
	t.Helper()
	args := append([]string{"--files-from", "-"}, extraArgs...)
	out, errOut, code := runPythonScriptInput(t, "", "ci_scope.py", env, fixture, args...)
	if code != 0 {
		t.Fatalf("ci_scope.py stdin failed: exit=%d stderr=%s stdout=%s", code, errOut, out)
	}
	return parseScopeResult(t, out)
}

func runScopeStdinFixture(t *testing.T, fixture []byte, extraArgs ...string) (scopeResult, string) {
	t.Helper()
	return runScopeStdinFixtureWithEnv(t, fixture, nil, extraArgs...)
}

func wantJobs(jobs ...string) map[string]bool {
	want := make(map[string]bool, len(allScopeJobs))
	for _, job := range allScopeJobs {
		want[job] = false
	}
	for _, job := range jobs {
		if _, ok := want[job]; !ok {
			panic("unknown logical job " + job)
		}
		want[job] = true
	}
	return want
}

func assertSelection(t *testing.T, res scopeResult, want map[string]bool) {
	t.Helper()
	if res.Mode != "selected" {
		t.Fatalf("mode = %q, want selected (reasons=%v)", res.Mode, res.Reasons)
	}
	for _, job := range allScopeJobs {
		if res.Selection[job] != want[job] {
			t.Errorf("selection[%q] = %v, want %v (all=%v)", job, res.Selection[job], want[job], res.Selection)
		}
	}
}

func assertFull(t *testing.T, res scopeResult) {
	t.Helper()
	if res.Mode != "full" {
		t.Fatalf("mode = %q, want full (reasons=%v selection=%v)", res.Mode, res.Reasons, res.Selection)
	}
	for _, job := range allScopeJobs {
		if !res.Selection[job] {
			t.Errorf("full selection[%q] = false, want true", job)
		}
	}
}

func TestScopeDocsOnly(t *testing.T) {
	fixture := []byte("M\tdocs/OPERATIONS.md\nM\tREADME.md\nA\t.specs/codebase/STACK.md\nM\topenspec/changes/example/proposal.md\nM\tnotes/todo.md\n")
	res, raw := runScopeFixture(t, fixture)
	assertSelection(t, res, wantJobs())
	if strings.Contains(raw, "OPERATIONS") || strings.Contains(raw, "proposal.md") {
		t.Fatalf("selector output must not echo repository paths: %s", raw)
	}
	again, rawAgain := runScopeFixture(t, fixture)
	if !reflect.DeepEqual(res, again) || raw != rawAgain {
		t.Fatalf("selector is not deterministic:\n%s\n%s", raw, rawAgain)
	}
}

func TestScopeGo(t *testing.T) {
	res, _ := runScopeFixture(t, []byte("M\tinternal/foo.go\n"))
	assertSelection(t, res, wantJobs("lint", "security", "test-build", "tui"))
}

func TestScopeBridge(t *testing.T) {
	cases := []struct {
		path string
		want map[string]bool
	}{
		{"bridge/index.ts", wantJobs("bridge-typecheck", "test-build")},
		{"bridge/package.json", wantJobs("bridge-typecheck", "test-build")},
		{"bridge/package-lock.json", wantJobs("bridge-typecheck")},
		{"bridge/src/helper.ts", wantJobs("bridge-typecheck")},
	}
	for _, tc := range cases {
		t.Run(strings.ReplaceAll(tc.path, "/", "_"), func(t *testing.T) {
			res, _ := runScopeFixture(t, []byte("M\t"+tc.path+"\n"))
			assertSelection(t, res, tc.want)
		})
	}
}

func TestScopeEmbeddedBridge(t *testing.T) {
	want := wantJobs("lint", "security", "test-build", "bridge-typecheck", "tui")
	for _, path := range []string{"internal/bridge/bundle.ts", "internal/bridge/bundle.js"} {
		t.Run(strings.ReplaceAll(path, "/", "_"), func(t *testing.T) {
			res, _ := runScopeFixture(t, []byte("M\t"+path+"\n"))
			assertSelection(t, res, want)
		})
	}
}

func TestScopeGoIPC(t *testing.T) {
	want := wantJobs("lint", "security", "test-build", "desktop-rune", "tui")
	for _, path := range []string{"internal/ipc/client.go", "internal/transport/ws.go", "internal/ipc/protocol.json"} {
		t.Run(strings.ReplaceAll(path, "/", "_"), func(t *testing.T) {
			res, _ := runScopeFixture(t, []byte("M\t"+path+"\n"))
			assertSelection(t, res, want)
		})
	}
}

func TestScopeRustIPCAndCargoManifests(t *testing.T) {
	want := wantJobs("test-build", "desktop-rune")
	paths := []string{
		"desktop-rune/crates/aurelia-ipc/src/lib.rs",
		"desktop-rune/crates/aurelia-ipc/Cargo.toml",
		"desktop-rune/Cargo.toml",
		"desktop-rune/Cargo.lock",
	}
	for _, path := range paths {
		t.Run(strings.ReplaceAll(path, "/", "_"), func(t *testing.T) {
			res, _ := runScopeFixture(t, []byte("M\t"+path+"\n"))
			assertSelection(t, res, want)
		})
	}
}

func TestScopeRune(t *testing.T) {
	res, _ := runScopeFixture(t, []byte("M\tdesktop-rune/src/main.rs\n"))
	assertSelection(t, res, wantJobs("desktop-rune"))

	target, _ := runScopeFixture(t, []byte("M\tdesktop-rune/target/debug/output\n"))
	assertFull(t, target)
}

func TestScopeSharedDeps(t *testing.T) {
	want := wantJobs("lint", "security", "test-build", "tui")
	for _, path := range []string{"go.mod", "go.sum"} {
		t.Run(strings.ReplaceAll(path, "/", "_"), func(t *testing.T) {
			res, _ := runScopeFixture(t, []byte("M\t"+path+"\n"))
			assertSelection(t, res, want)
		})
	}
}

func TestScopeRenameDeleteAndMaliciousNames(t *testing.T) {
	deleted, _ := runScopeFixture(t, []byte("D\tdesktop-rune/Cargo.toml\nA\tdocs/new.md\n"))
	assertSelection(t, deleted, wantJobs("test-build", "desktop-rune"))

	renamed, _ := runScopeFixture(t, []byte("R100\tbridge/index.ts\tbridge/renamed.ts\n"))
	assertSelection(t, renamed, wantJobs("bridge-typecheck", "test-build"))

	nulDeleted, _ := runScopeFixture(t, []byte("D\x00bridge/index.ts\x00A\x00docs/new.md\x00"))
	assertSelection(t, nulDeleted, wantJobs("bridge-typecheck", "test-build"))

	newlinePath, raw := runScopeFixture(t, []byte("M\x00docs/line\nbreak.md\x00"))
	assertSelection(t, newlinePath, wantJobs())
	if strings.Contains(raw, "line") {
		t.Fatalf("selector output leaked path content: %s", raw)
	}

	injected, rawInjected := runScopeFixture(t, []byte("M\tdocs/$(touch pwned).md\n"))
	assertSelection(t, injected, wantJobs())
	if strings.Contains(rawInjected, "pwned") {
		t.Fatalf("selector output leaked malicious path: %s", rawInjected)
	}
}

func TestScopeUnknownIncompleteAndMalformed(t *testing.T) {
	cases := map[string][]byte{
		"unknown-path":   []byte("M\tassets/logo.png\n"),
		"unknown-status": []byte("X\tdocs/a.md\n"),
		"malformed-line": []byte("M\n"),
		"path-traversal": []byte("M\tdocs/../.github/workflows/ci.yml\n"),
		"backslash-path": []byte("M\tdocs/..\\.github\\ci.yml\n"),
		"non-utf8":       []byte("M\tdocs/\xff.md\n"),
		"empty-diff":     []byte(""),
		"empty-nul-path": []byte("M\x00\x00"),
	}
	for name, fixture := range cases {
		t.Run(name, func(t *testing.T) {
			res, _ := runScopeFixture(t, fixture)
			assertFull(t, res)
		})
	}
}

func TestScopeOwnCI(t *testing.T) {
	for _, path := range []string{".github/workflows/ci-next.yml", "Makefile", "scripts/sync-pi-sdk.sh"} {
		t.Run(strings.ReplaceAll(path, "/", "_"), func(t *testing.T) {
			res, _ := runScopeFixture(t, []byte("M\t"+path+"\n"))
			assertFull(t, res)
		})
	}
}

func TestScopeReleaseTagManual(t *testing.T) {
	docsFixture := []byte("M\tdocs/OPERATIONS.md\n")
	cases := [][]string{
		{"--event", "release"},
		{"--event", "workflow_dispatch"},
		{"--event", "push", "--ref", "refs/tags/v1.2.3"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			res, _ := runScopeFixture(t, docsFixture, args...)
			assertFull(t, res)
		})
	}
}

func gitCommand(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, errOut, code := runCommand(t, dir, nil, "git", args...)
	if code != 0 {
		t.Fatalf("git %v failed: exit=%d stdout=%s stderr=%s", args, code, out, errOut)
	}
	return strings.TrimSpace(out)
}

func writeRepoFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(full), err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

func mustParseScope(t *testing.T, stdout, stderr string, code int) scopeResult {
	t.Helper()
	if code != 0 {
		t.Fatalf("ci_scope.py failed in git mode: exit=%d stderr=%s stdout=%s", code, stderr, stdout)
	}
	res, _ := parseScopeResult(t, stdout)
	return res
}

func TestScopeGitModeMergeBaseAndFallbacks(t *testing.T) {
	dir := t.TempDir()
	gitCommand(t, dir, "init", "-b", "main")
	gitCommand(t, dir, "config", "user.email", "ci@example.test")
	gitCommand(t, dir, "config", "user.name", "CI Test")
	gitCommand(t, dir, "config", "core.hooksPath", "/dev/null")

	writeRepoFile(t, dir, "docs/base.md", "base\n")
	gitCommand(t, dir, "add", "-A")
	gitCommand(t, dir, "commit", "-m", "base")
	baseCommit := gitCommand(t, dir, "rev-parse", "HEAD")

	gitCommand(t, dir, "checkout", "-b", "feature")
	writeRepoFile(t, dir, "internal/feature.go", "package internal\n")
	gitCommand(t, dir, "add", "-A")
	gitCommand(t, dir, "commit", "-m", "feature")
	featureSHA := gitCommand(t, dir, "rev-parse", "HEAD")

	gitCommand(t, dir, "checkout", "main")
	writeRepoFile(t, dir, "desktop-rune/src/main.rs", "fn main() {}\n")
	gitCommand(t, dir, "add", "-A")
	gitCommand(t, dir, "commit", "-m", "main moved")
	mainSHA := gitCommand(t, dir, "rev-parse", "HEAD")

	out, errOut, code := runPythonScript(t, dir, "ci_scope.py", nil,
		"--event", "pull_request", "--base", mainSHA, "--head", featureSHA)
	res := mustParseScope(t, out, errOut, code)
	assertSelection(t, res, wantJobs("lint", "security", "test-build", "tui"))

	pushOut, pushErr, pushCode := runPythonScript(t, dir, "ci_scope.py", nil,
		"--event", "push", "--ref", "refs/heads/main", "--base", baseCommit, "--head", featureSHA)
	pushRes := mustParseScope(t, pushOut, pushErr, pushCode)
	assertSelection(t, pushRes, wantJobs("lint", "security", "test-build", "tui"))

	zero := strings.Repeat("0", 40)
	zeroOut, zeroErr, zeroCode := runPythonScript(t, dir, "ci_scope.py", nil,
		"--event", "push", "--base", zero, "--head", featureSHA)
	zeroRes := mustParseScope(t, zeroOut, zeroErr, zeroCode)
	assertFull(t, zeroRes)

	missingOut, missingErr, missingCode := runPythonScript(t, dir, "ci_scope.py", nil,
		"--event", "pull_request", "--base", "deadbeefdeadbeef", "--head", featureSHA)
	missingRes := mustParseScope(t, missingOut, missingErr, missingCode)
	assertFull(t, missingRes)
}
