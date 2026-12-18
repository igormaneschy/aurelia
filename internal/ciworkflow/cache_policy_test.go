package ciworkflow

import (
	"fmt"
	"strings"
	"testing"
)

// setup-node v6 action inputs are strings: cache: false arrives as the
// literal "false" and fails with "Caching for 'false' is not supported".
// The staging workflow must omit cache and disable automatic package-manager
// caching explicitly while keeping the reviewed actions/cache step.
func TestSetupNodeCacheDisabledSafely(t *testing.T) {
	wf, _ := loadWorkflow(t, "ci-next.yml")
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
		t.Fatal("ci-next.yml has no setup-node step")
	}

	bridgeJob := workflowJob(t, wf, "next-bridge-typecheck")
	cacheStep := findStepByUsesPrefix(t, jobSteps(t, bridgeJob, "next-bridge-typecheck"), "actions/cache@", "next-bridge-typecheck")
	cacheWith := asMap(t, cacheStep["with"], "next-bridge-typecheck.cache.with")
	if path := fmt.Sprint(cacheWith["path"]); strings.Contains(path, "node_modules") || !strings.Contains(path, "~/.npm") {
		t.Errorf("next-bridge-typecheck cache path = %q, want ~/.npm dependency cache only", path)
	}
	key := asString(t, cacheWith["key"], "next-bridge-typecheck.cache.key")
	for _, want := range []string{"runner.os", "26.14.0", "hashFiles('bridge/package-lock.json')"} {
		if !strings.Contains(key, want) {
			t.Errorf("next-bridge-typecheck cache key %q missing %q", key, want)
		}
	}
}

func TestGoJobsCacheModulesAndBuild(t *testing.T) {
	wf, _ := loadWorkflow(t, "ci-next.yml")
	jobs := workflowJobs(t, wf)
	expected := map[string]string{
		"next-lint":             "1.27.0",
		"next-security":         "1.27.5",
		"next-test-build":       "1.27.5",
		"next-tui-linux-amd64":  "1.27.5",
		"next-tui-linux-arm64":  "1.27.5",
		"next-tui-darwin-amd64": "1.27.5",
		"next-tui-darwin-arm64": "1.27.5",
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
		t.Fatalf("ci-next.yml missing Go job %q", id)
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
	wf, _ := loadWorkflow(t, "ci-next.yml")
	for id, rawJob := range workflowJobs(t, wf) {
		if id == "next-lint" {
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

func TestRequiredGovulncheckWorkflowUsesPatchedPins(t *testing.T) {
	wf, _ := loadWorkflow(t, "govulncheck.yml")
	job := workflowJob(t, wf, "govulncheck")
	steps := jobSteps(t, job, "govulncheck")
	setup := findStepByUsesPrefix(t, steps, "actions/setup-go@", "govulncheck")
	with := asMap(t, setup["with"], "govulncheck.setup-go.with")
	if got := asString(t, with["go-version"], "govulncheck.go-version"); got != "1.27.5" {
		t.Errorf("govulncheck go-version = %q, want 1.27.5", got)
	}
	install := ""
	for _, step := range steps {
		if strings.Contains(stepRun(step), "govulncheck") && strings.Contains(stepRun(step), "go install") {
			install = stepRun(step)
		}
	}
	if !strings.Contains(install, "golang.org/x/vuln/cmd/govulncheck@v1.11.0") {
		t.Errorf("govulncheck install = %q, want pinned v1.11.0", install)
	}
}
