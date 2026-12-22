package ciworkflow

import (
	"strings"
	"testing"
)

type bridgeSyncStep struct {
	name string
	run  string
}

func bridgeSyncSteps(t *testing.T) (all []bridgeSyncStep, cmpSteps []bridgeSyncStep, gitSteps []bridgeSyncStep) {
	t.Helper()
	wf, _ := loadWorkflow(t, "ci.yml")
	job := workflowJob(t, wf, "bridge-typecheck")
	for _, step := range jobSteps(t, job, "bridge-typecheck") {
		run := stepRun(step)
		if run == "" {
			continue
		}
		isCmp := strings.Contains(run, "cmp ")
		isGit := strings.Contains(run, "git diff --stat --exit-code bridge/bundle.js internal/bridge/bundle.js")
		if !isCmp && !isGit {
			continue
		}
		item := bridgeSyncStep{name: stepName(step), run: run}
		all = append(all, item)
		if isCmp {
			cmpSteps = append(cmpSteps, item)
		}
		if isGit {
			gitSteps = append(gitSteps, item)
		}
	}
	return all, cmpSteps, gitSteps
}

func runBridgeSyncSteps(t *testing.T, dir string, steps []bridgeSyncStep) (int, string) {
	t.Helper()
	var combined strings.Builder
	for _, step := range steps {
		out, errOut, code := runCommand(t, dir, nil, "bash", "-e", "-c", step.run)
		combined.WriteString("[" + step.name + "]\n" + out + errOut)
		if code != 0 {
			return code, combined.String()
		}
	}
	return 0, combined.String()
}

func initBridgeSyncRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	gitCommand(t, dir, "init", "-b", "main")
	gitCommand(t, dir, "config", "user.email", "ci@example.test")
	gitCommand(t, dir, "config", "user.name", "CI Test")
	gitCommand(t, dir, "config", "core.hooksPath", "/dev/null")
	for path, content := range files {
		writeRepoFile(t, dir, path, content)
	}
	gitCommand(t, dir, "add", "-A")
	gitCommand(t, dir, "commit", "-m", "baseline")
	return dir
}

// bridgeSyncFiles models the sync contract after bridge-responsibility-split:
// bridge/index.ts is the editable entry source; internal/bridge/bundle.ts is
// the embedded fallback and a byte copy of the GENERATED bridge/bundle.js (not
// of index.ts); internal/bridge/bundle.js is the second generated copy.
func bridgeSyncFiles(entryTS, generatedJS, embeddedJS, embeddedTS string) map[string]string {
	return map[string]string{
		"bridge/index.ts":           entryTS,
		"bridge/bundle.js":          generatedJS,
		"internal/bridge/bundle.js": embeddedJS,
		"internal/bridge/bundle.ts": embeddedTS,
	}
}

func assertBridgeSyncStepsPresent(t *testing.T, allSteps, cmpSteps, gitSteps []bridgeSyncStep) {
	t.Helper()
	if len(cmpSteps) == 0 {
		t.Fatal("bridge-typecheck must run direct cmp checks for the generated bundle copies")
	}
	cmpJoined := ""
	for _, step := range cmpSteps {
		cmpJoined += step.run + "\n"
	}
	for _, want := range []string{
		"cmp -s bridge/bundle.js internal/bridge/bundle.ts",
		"cmp -s bridge/bundle.js internal/bridge/bundle.js",
	} {
		if !strings.Contains(cmpJoined, want) {
			t.Errorf("bridge cmp step missing %q:\n%s", want, cmpJoined)
		}
	}
	if len(gitSteps) == 0 || !strings.Contains(gitSteps[0].run, "git diff --stat --exit-code bridge/bundle.js internal/bridge/bundle.js") {
		t.Error("bridge-typecheck must keep the rebuild-vs-tracked git diff check")
	}
	if len(allSteps) < 2 {
		t.Fatalf("expected both direct cmp and git diff bridge verification steps, got %d", len(allSteps))
	}
}

func assertEqualBridgeCopiesPass(t *testing.T, allSteps []bridgeSyncStep) {
	t.Helper()
	dir := initBridgeSyncRepo(t, bridgeSyncFiles("export const x = 1;\n", "// bundle v1\n", "// bundle v1\n", "// bundle v1\n"))
	if code, out := runBridgeSyncSteps(t, dir, allSteps); code != 0 {
		t.Fatalf("equal copies must pass, got exit=%d:\n%s", code, out)
	}
}

func assertBridgeJSDriftCaught(t *testing.T, allSteps, cmpSteps, gitSteps []bridgeSyncStep) {
	t.Helper()
	// bundle.ts stays in sync with the generated output so the embedded-JS
	// copy is the only drifted artifact.
	dir := initBridgeSyncRepo(t, bridgeSyncFiles("export const x = 1;\n", "// generated\n", "// embedded stale\n", "// generated\n"))
	if code, out := runBridgeSyncSteps(t, dir, gitSteps); code != 0 {
		t.Fatalf("git diff should pass for committed JS drift, got exit=%d:\n%s", code, out)
	}
	if code, _ := runBridgeSyncSteps(t, dir, cmpSteps); code == 0 {
		t.Fatal("direct cmp must fail when generated JS differs from internal/bridge/bundle.js")
	}
	if code, _ := runBridgeSyncSteps(t, dir, allSteps); code == 0 {
		t.Fatal("full bridge verification must fail on embedded JS drift")
	}
}

// assertBridgeEmbeddedBundleDriftCaught proves the embedded fallback copy is
// guarded: a stale internal/bridge/bundle.ts (committed, so git diff cannot
// see it) must still fail the direct cmp against the generated bundle.
func assertBridgeEmbeddedBundleDriftCaught(t *testing.T, allSteps, cmpSteps, gitSteps []bridgeSyncStep) {
	t.Helper()
	files := bridgeSyncFiles("export const x = 1;\n", "// bundle v1\n", "// bundle v1\n", "// bundle v1\n")
	files["internal/bridge/bundle.ts"] = "// stale embedded fallback\n"
	dir := initBridgeSyncRepo(t, files)
	if code, out := runBridgeSyncSteps(t, dir, gitSteps); code != 0 {
		t.Fatalf("git diff should pass for committed embedded drift, got exit=%d:\n%s", code, out)
	}
	if code, _ := runBridgeSyncSteps(t, dir, cmpSteps); code == 0 {
		t.Fatal("direct cmp must fail when internal/bridge/bundle.ts differs from generated bridge/bundle.js")
	}
	if code, _ := runBridgeSyncSteps(t, dir, allSteps); code == 0 {
		t.Fatal("full bridge verification must fail on embedded bundle.ts drift")
	}
}

func assertBridgeBuildDriftCaught(t *testing.T, allSteps, cmpSteps, gitSteps []bridgeSyncStep) {
	t.Helper()
	dir := initBridgeSyncRepo(t, bridgeSyncFiles("export const x = 1;\n", "// old tracked\n", "// old tracked\n", "// old tracked\n"))
	writeRepoFile(t, dir, "bridge/bundle.js", "// newly generated\n")
	writeRepoFile(t, dir, "internal/bridge/bundle.js", "// newly generated\n")
	writeRepoFile(t, dir, "internal/bridge/bundle.ts", "// newly generated\n")
	if code, out := runBridgeSyncSteps(t, dir, cmpSteps); code != 0 {
		t.Fatalf("direct cmp should pass when all generated copies were regenerated, got exit=%d:\n%s", code, out)
	}
	if code, _ := runBridgeSyncSteps(t, dir, gitSteps); code == 0 {
		t.Fatal("git diff must fail when rebuilt JS differs from tracked files")
	}
	if code, _ := runBridgeSyncSteps(t, dir, allSteps); code == 0 {
		t.Fatal("full bridge verification must fail on build-vs-tracked drift")
	}
}

func TestOptimizedWorkflowBridgeSyncBehavior(t *testing.T) {
	allSteps, cmpSteps, gitSteps := bridgeSyncSteps(t)
	assertBridgeSyncStepsPresent(t, allSteps, cmpSteps, gitSteps)
	t.Run("equal copies pass", func(t *testing.T) { assertEqualBridgeCopiesPass(t, allSteps) })
	t.Run("embedded JS drift independent of git diff", func(t *testing.T) {
		assertBridgeJSDriftCaught(t, allSteps, cmpSteps, gitSteps)
	})
	t.Run("embedded bundle.ts drift independent of git diff", func(t *testing.T) {
		assertBridgeEmbeddedBundleDriftCaught(t, allSteps, cmpSteps, gitSteps)
	})
	t.Run("build drift against tracked fails", func(t *testing.T) {
		assertBridgeBuildDriftCaught(t, allSteps, cmpSteps, gitSteps)
	})
}
