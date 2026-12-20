package ciworkflow

import (
	"fmt"
	"strings"
	"testing"
)

// setup-node v6 action inputs are strings: cache: false arrives as the
// literal "false" and fails with "Caching for 'false' is not supported".
// The final ci.yml workflow must omit cache and disable automatic package-manager
// caching explicitly while keeping the reviewed actions/cache step.
func TestSetupNodeCacheDisabledSafely(t *testing.T) {
	wf, _ := loadWorkflow(t, "ci.yml")
	jobs := workflowJobs(t, wf)
	foundSetupNode := false
	for id, rawJob := range jobs {
		job := asMap(t, rawJob, "jobs."+id)
		for index, step := range jobSteps(t, job, "jobs."+id) {
			uses := stepUses(step)
			if !strings.HasPrefix(uses, "actions/setup-node@") {
				continue
			}
			foundSetupNode = true
			label := fmt.Sprintf("%s.steps[%d]", id, index)
			withRaw, ok := step["with"]
			if !ok {
				t.Fatalf("%s: setup-node missing with block", label)
			}
			with := asMap(t, withRaw, label+".with")
			if cache, ok := with["cache"]; ok {
				t.Errorf("%s: setup-node cache = %v, must be omitted; supported values are npm/yarn/pnpm", label, cache)
			}
			if pmCache, ok := with["package-manager-cache"]; !ok || pmCache != false {
				t.Errorf("%s: setup-node package-manager-cache = %v, want explicit false", label, pmCache)
			}
		}
	}
	if !foundSetupNode {
		t.Fatal("ci.yml has no setup-node step")
	}

	bridgeJob := workflowJob(t, wf, "bridge-typecheck")
	cacheStep := findStepByUsesPrefix(t, jobSteps(t, bridgeJob, "bridge-typecheck"), "actions/cache@", "bridge-typecheck")
	cacheWith := asMap(t, cacheStep["with"], "bridge-typecheck.cache.with")
	if path := fmt.Sprint(cacheWith["path"]); strings.Contains(path, "node_modules") || !strings.Contains(path, "~/.npm") {
		t.Errorf("bridge-typecheck cache path = %q, want ~/.npm dependency cache only", path)
	}
	key := asString(t, cacheWith["key"], "bridge-typecheck.cache.key")
	for _, want := range []string{"runner.os", "26.14.0", "hashFiles('bridge/package-lock.json')"} {
		if !strings.Contains(key, want) {
			t.Errorf("bridge-typecheck cache key %q missing %q", key, want)
		}
	}
}

func TestGoJobsCacheModulesAndBuild(t *testing.T) {
	wf, _ := loadWorkflow(t, "ci.yml")
	jobs := workflowJobs(t, wf)
	expected := map[string]string{
		"lint":             "1.27.0",
		"security":         "1.27.5",
		"test-build":       "1.27.5",
		"tui-linux-amd64":  "1.27.5",
		"tui-linux-arm64":  "1.27.5",
		"tui-darwin-amd64": "1.27.5",
		"tui-darwin-arm64": "1.27.5",
	}
	for id, version := range expected {
		assertGoJobCachesModulesAndBuild(t, jobs, id, version)
	}
	for id, rawJob := range jobs {
		if _, isGo := expected[id]; isGo {
			continue
		}
		assertNonGoCachesExcludeGoBuild(t, id, asMap(t, rawJob, "jobs."+id))
	}
}

func assertGoJobCachesModulesAndBuild(t *testing.T, jobs map[string]any, id, version string) {
	t.Helper()
	rawJob, ok := jobs[id]
	if !ok {
		t.Fatalf("ci.yml missing Go job %q", id)
	}
	job := asMap(t, rawJob, "jobs."+id)
	var cacheStep map[string]any
	cacheCount := 0
	for _, step := range jobSteps(t, job, "jobs."+id) {
		if strings.HasPrefix(stepUses(step), "actions/cache@") {
			cacheCount++
			cacheStep = step
		}
	}
	if cacheCount != 1 || cacheStep == nil {
		t.Fatalf("%s actions/cache steps = %d, want 1", id, cacheCount)
	}
	with := asMap(t, cacheStep["with"], id+".cache.with")
	path := fmt.Sprint(with["path"])
	for _, want := range []string{"~/go/pkg/mod", "~/.cache/go-build"} {
		if !strings.Contains(path, want) {
			t.Errorf("%s cache path = %q, missing %q", id, path, want)
		}
	}
	key := asString(t, with["key"], id+".cache.key")
	for _, want := range []string{"runner.os", "go-build-" + version + "-", "hashFiles('**/go.sum')"} {
		if !strings.Contains(key, want) {
			t.Errorf("%s cache key %q missing %q", id, key, want)
		}
	}
	restore := fmt.Sprint(with["restore-keys"])
	for _, want := range []string{"runner.os", "go-build-" + version + "-"} {
		if !strings.Contains(restore, want) {
			t.Errorf("%s restore-keys %q missing %q", id, restore, want)
		}
	}
}

func assertNonGoCachesExcludeGoBuild(t *testing.T, id string, job map[string]any) {
	t.Helper()
	for index, step := range jobSteps(t, job, "jobs."+id) {
		if !strings.HasPrefix(stepUses(step), "actions/cache@") {
			continue
		}
		with := asMap(t, step["with"], fmt.Sprintf("jobs.%s.steps[%d].with", id, index))
		if path := fmt.Sprint(with["path"]); strings.Contains(path, "go-build") {
			t.Errorf("%s step %d non-Go cache path = %q must not include go-build", id, index, path)
		}
	}
}

func TestNonLintGoPinsUsePatchedToolchain(t *testing.T) {
	wf, _ := loadWorkflow(t, "ci.yml")
	for id, rawJob := range workflowJobs(t, wf) {
		if id == "lint" {
			continue
		}
		job := asMap(t, rawJob, "jobs."+id)
		for _, step := range jobSteps(t, job, "jobs."+id) {
			if !strings.HasPrefix(stepUses(step), "actions/setup-go@") {
				continue
			}
			with := asMap(t, step["with"], id+".setup-go.with")
			if got := asString(t, with["go-version"], id+".go-version"); got != "1.27.5" {
				t.Errorf("%s go-version = %q, want 1.27.5", id, got)
			}
		}
	}
}

func TestFinalSecurityJobUsesPinnedGovulncheck(t *testing.T) {
	wf, _ := loadWorkflow(t, "ci.yml")
	job := workflowJob(t, wf, "security")
	steps := jobSteps(t, job, "security")
	setup := findStepByUsesPrefix(t, steps, "actions/setup-go@", "security")
	with := asMap(t, setup["with"], "security.setup-go.with")
	if got := asString(t, with["go-version"], "security.go-version"); got != "1.27.5" {
		t.Errorf("security go-version = %q, want 1.27.5", got)
	}
	runs := 0
	pinned := false
	for _, step := range steps {
		run := stepRun(step)
		if !strings.Contains(run, "govulncheck") {
			continue
		}
		runs++
		if run == "go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./..." {
			pinned = true
		}
	}
	if runs != 1 || !pinned {
		t.Errorf("security govulncheck runs = %d (pinned=%v), want exactly one pinned v1.11.0 invocation", runs, pinned)
	}
}
