package ciworkflow

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func loadYAMLFile(t *testing.T, relPath string) (map[string]any, string) {
	t.Helper()
	full := filepath.Join(repoRoot(t), relPath)
	rawBytes, err := os.ReadFile(full)
	if err != nil {
		t.Fatalf("read %s: %v", relPath, err)
	}
	var decoded any
	if err := yaml.Unmarshal(rawBytes, &decoded); err != nil {
		t.Fatalf("parse %s: %v", relPath, err)
	}
	return asMap(t, decoded, relPath), string(rawBytes)
}

func loadWorkflow(t *testing.T, name string) (map[string]any, string) {
	t.Helper()
	return loadYAMLFile(t, filepath.Join(".github", "workflows", name))
}

func asMap(t *testing.T, v any, label string) map[string]any {
	t.Helper()
	switch typed := v.(type) {
	case map[string]any:
		return typed
	case map[any]any:
		converted := make(map[string]any, len(typed))
		for key, value := range typed {
			converted[fmt.Sprint(key)] = value
		}
		return converted
	default:
		t.Fatalf("%s: expected mapping, got %T", label, v)
		return nil
	}
}

func optionalMap(v any) (map[string]any, bool) {
	switch typed := v.(type) {
	case map[string]any:
		return typed, true
	case map[any]any:
		converted := make(map[string]any, len(typed))
		for key, value := range typed {
			converted[fmt.Sprint(key)] = value
		}
		return converted, true
	default:
		return nil, false
	}
}

func asString(t *testing.T, v any, label string) string {
	t.Helper()
	s, ok := v.(string)
	if !ok {
		t.Fatalf("%s: expected string, got %T (%v)", label, v, v)
	}
	return s
}

func asList(t *testing.T, v any, label string) []any {
	t.Helper()
	switch typed := v.(type) {
	case []any:
		return typed
	case []string:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = item
		}
		return out
	default:
		t.Fatalf("%s: expected list, got %T", label, v)
		return nil
	}
}

func stringItems(t *testing.T, v any, label string) []string {
	t.Helper()
	items := asList(t, v, label)
	out := make([]string, 0, len(items))
	for i, item := range items {
		out = append(out, asString(t, item, fmt.Sprintf("%s[%d]", label, i)))
	}
	return out
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func workflowTriggers(t *testing.T, wf map[string]any) map[string]any {
	t.Helper()
	for _, key := range []string{"on", "true"} {
		value, ok := wf[key]
		if !ok {
			continue
		}
		if mapping, ok := optionalMap(value); ok {
			return mapping
		}
		if scalar, ok := value.(string); ok {
			return map[string]any{scalar: nil}
		}
		t.Fatalf("workflow on trigger has unsupported shape %T", value)
	}
	t.Fatal("workflow has no on trigger")
	return nil
}

func workflowJobs(t *testing.T, wf map[string]any) map[string]any {
	t.Helper()
	return asMap(t, wf["jobs"], "jobs")
}

func workflowJob(t *testing.T, wf map[string]any, id string) map[string]any {
	t.Helper()
	jobs := workflowJobs(t, wf)
	raw, ok := jobs[id]
	if !ok {
		t.Fatalf("job %q not found; jobs=%v", id, sortedKeys(jobs))
	}
	return asMap(t, raw, "jobs."+id)
}

func jobSteps(t *testing.T, job map[string]any, label string) []map[string]any {
	t.Helper()
	raw, ok := job["steps"]
	if !ok {
		t.Fatalf("%s has no steps", label)
	}
	items := asList(t, raw, label+".steps")
	steps := make([]map[string]any, 0, len(items))
	for i, item := range items {
		steps = append(steps, asMap(t, item, fmt.Sprintf("%s.steps[%d]", label, i)))
	}
	return steps
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func stepUses(step map[string]any) string {
	value, _ := step["uses"].(string)
	return value
}

func stepRun(step map[string]any) string {
	value, _ := step["run"].(string)
	return value
}

func stepName(step map[string]any) string {
	value, _ := step["name"].(string)
	return value
}

func findStepByUsesPrefix(t *testing.T, steps []map[string]any, prefix, label string) map[string]any {
	t.Helper()
	for _, step := range steps {
		if strings.HasPrefix(stepUses(step), prefix) {
			return step
		}
	}
	t.Fatalf("%s: no step uses prefix %q", label, prefix)
	return nil
}

func stepEnv(t *testing.T, step map[string]any, label string) map[string]any {
	t.Helper()
	raw, ok := step["env"]
	if !ok {
		return map[string]any{}
	}
	return asMap(t, raw, label+".env")
}

func assertReadOnlyPermissionsMap(t *testing.T, raw any, label string) {
	t.Helper()
	perms := asMap(t, raw, label)
	for scope, level := range perms {
		text, ok := level.(string)
		if !ok {
			t.Fatalf("%s[%s]: expected string, got %T", label, scope, level)
		}
		if text != "read" {
			t.Errorf("%s[%s] = %q, want read-only", label, scope, text)
		}
	}
}

func assertWorkflowPermissionsReadOnly(t *testing.T, wf map[string]any, label string) {
	t.Helper()
	raw, ok := wf["permissions"]
	if !ok {
		t.Fatalf("%s: workflow-level permissions are missing", label)
	}
	assertReadOnlyPermissionsMap(t, raw, label+".permissions")
	jobs := workflowJobs(t, wf)
	for id, rawJob := range jobs {
		job := asMap(t, rawJob, label+".jobs."+id)
		if jobPerms, ok := job["permissions"]; ok {
			assertReadOnlyPermissionsMap(t, jobPerms, label+".jobs."+id+".permissions")
		}
	}
}

func assertPinnedActions(t *testing.T, raw, label string) {
	t.Helper()
	sha := regexp.MustCompile(`^[0-9a-f]{40}$`)
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "uses:") && !strings.HasPrefix(trimmed, "- uses:") {
			continue
		}
		index := strings.Index(line, "uses:")
		rest := strings.TrimSpace(line[index+len("uses:"):])
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		ref := fields[0]
		if strings.HasPrefix(ref, "./") {
			continue
		}
		parts := strings.SplitN(ref, "@", 2)
		if len(parts) != 2 || !sha.MatchString(parts[1]) {
			t.Errorf("%s: action %q is not pinned to a full 40-char SHA", label, ref)
		}
		if !strings.Contains(line, "#") {
			t.Errorf("%s: pinned action line lacks readable version comment: %s", label, strings.TrimSpace(line))
		}
	}
}

func assertNoContinueOnError(t *testing.T, raw, label string) {
	t.Helper()
	if strings.Contains(strings.ToLower(raw), "continue-on-error") {
		t.Errorf("%s: continue-on-error is forbidden", label)
	}
}

func assertNoRepositorySecrets(t *testing.T, raw, label string, allowGithubToken bool) {
	t.Helper()
	re := regexp.MustCompile(`secrets\.([A-Za-z0-9_]+)`)
	matches := re.FindAllStringSubmatch(raw, -1)
	for _, match := range matches {
		name := match[1]
		if allowGithubToken && name == "GITHUB_TOKEN" {
			continue
		}
		t.Errorf("%s: forbidden secret reference secrets.%s", label, name)
	}
}

func assertNoSelfHosted(t *testing.T, raw, label string) {
	t.Helper()
	if strings.Contains(strings.ToLower(raw), "self-hosted") {
		t.Errorf("%s: self-hosted runners are forbidden", label)
	}
}

func assertCheckoutNoPersistence(t *testing.T, job map[string]any, label string) {
	t.Helper()
	steps := jobSteps(t, job, label)
	checkout := findStepByUsesPrefix(t, steps, "actions/checkout@", label)
	withRaw, ok := checkout["with"]
	if !ok {
		t.Fatalf("%s: checkout step missing with block", label)
	}
	with := asMap(t, withRaw, label+".checkout.with")
	persist, ok := with["persist-credentials"]
	if !ok {
		t.Fatalf("%s: checkout step missing persist-credentials: false", label)
	}
	value, ok := persist.(bool)
	if !ok || value {
		t.Fatalf("%s: checkout persist-credentials = %v, want false", label, persist)
	}
}

func assertTriggersNoPathFilters(t *testing.T, wf map[string]any, label string) {
	t.Helper()
	triggers := workflowTriggers(t, wf)
	if _, ok := triggers["pull_request_target"]; ok {
		t.Errorf("%s: pull_request_target is forbidden", label)
	}
	for event, raw := range triggers {
		if mapping, ok := optionalMap(raw); ok {
			if _, hasPaths := mapping["paths"]; hasPaths {
				t.Errorf("%s: trigger %s has paths filter", label, event)
			}
			if _, hasIgnore := mapping["paths-ignore"]; hasIgnore {
				t.Errorf("%s: trigger %s has paths-ignore filter", label, event)
			}
		}
	}
}

func assertSupportedTriggers(t *testing.T, wf map[string]any, label string) {
	t.Helper()
	assertTriggersNoPathFilters(t, wf, label)
	triggers := workflowTriggers(t, wf)
	for _, event := range []string{"pull_request", "push", "release", "workflow_dispatch"} {
		if _, ok := triggers[event]; !ok {
			t.Errorf("%s: missing trigger %s", label, event)
		}
	}
	push := asMap(t, triggers["push"], label+".on.push")
	branches := stringItems(t, push["branches"], label+".on.push.branches")
	if !containsString(branches, "main") {
		t.Errorf("%s: push branches = %v, want main", label, branches)
	}
	tags := stringItems(t, push["tags"], label+".on.push.tags")
	if !containsString(tags, "v*") {
		t.Errorf("%s: push tags = %v, want v*", label, tags)
	}
	release := asMap(t, triggers["release"], label+".on.release")
	types := stringItems(t, release["types"], label+".on.release.types")
	if !containsString(types, "published") {
		t.Errorf("%s: release types = %v, want published", label, types)
	}
}

func assertPRConcurrency(t *testing.T, wf map[string]any, label string) {
	t.Helper()
	raw, ok := wf["concurrency"]
	if !ok {
		t.Fatalf("%s: missing concurrency block", label)
	}
	conc := asMap(t, raw, label+".concurrency")
	group := asString(t, conc["group"], label+".concurrency.group")
	for _, want := range []string{
		"github.workflow",
		"github.event_name == 'pull_request'",
		"github.event.pull_request.number",
		"github.run_id",
	} {
		if !strings.Contains(group, want) {
			t.Errorf("%s: concurrency group %q missing %q", label, group, want)
		}
	}
	cancel := strings.TrimSpace(asString(t, conc["cancel-in-progress"], label+".concurrency.cancel-in-progress"))
	cancel = strings.TrimSpace(strings.TrimPrefix(strings.TrimSuffix(cancel, "}}"), "${{"))
	if cancel != "github.event_name == 'pull_request'" {
		t.Errorf("%s: cancel-in-progress = %q, want PR-only expression", label, cancel)
	}
}

type workflowJobIdentity struct {
	workflow string
	id       string
	name     string
}

func allWorkflowJobIdentities(t *testing.T) []workflowJobIdentity {
	t.Helper()
	dir := filepath.Join(repoRoot(t), ".github", "workflows")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read workflows dir: %v", err)
	}
	var identities []workflowJobIdentity
	for _, entry := range entries {
		if entry.IsDir() || (!strings.HasSuffix(entry.Name(), ".yml") && !strings.HasSuffix(entry.Name(), ".yaml")) {
			continue
		}
		wf, _ := loadWorkflow(t, entry.Name())
		rawJobs, ok := wf["jobs"]
		if !ok {
			continue
		}
		jobs := asMap(t, rawJobs, entry.Name()+".jobs")
		for id, rawJob := range jobs {
			job := asMap(t, rawJob, entry.Name()+".jobs."+id)
			visible := id
			if rawName, ok := job["name"]; ok {
				visible = asString(t, rawName, entry.Name()+".jobs."+id+".name")
			}
			identities = append(identities, workflowJobIdentity{workflow: entry.Name(), id: id, name: visible})
		}
	}
	return identities
}

func assertUniqueWorkflowIdentities(t *testing.T) {
	t.Helper()
	ids := make(map[string]string)
	names := make(map[string]string)
	for _, identity := range allWorkflowJobIdentities(t) {
		if previous, ok := ids[identity.id]; ok {
			t.Errorf("duplicate job id %q in %s and %s", identity.id, previous, identity.workflow)
		}
		ids[identity.id] = identity.workflow
		if previous, ok := names[identity.name]; ok {
			t.Errorf("duplicate visible job name %q in %s and %s", identity.name, previous, identity.workflow)
		}
		names[identity.name] = identity.workflow
	}
}

func TestOptimizedWorkflowTopology(t *testing.T) {
	wf, raw := loadWorkflow(t, "ci-next.yml")
	label := "ci-next.yml"

	if name := asString(t, wf["name"], label+".name"); name != "ci-next" {
		t.Errorf("workflow name = %q, want ci-next", name)
	}
	assertSupportedTriggers(t, wf, label)
	if strings.Contains(raw, "pull_request_target") {
		t.Error("ci-next.yml contains pull_request_target")
	}
	assertWorkflowPermissionsReadOnly(t, wf, label)
	assertPRConcurrency(t, wf, label)
	assertNoContinueOnError(t, raw, label)
	assertNoSelfHosted(t, raw, label)
	assertPinnedActions(t, raw, label)
	assertNoRepositorySecrets(t, raw, label, false)

	jobs := workflowJobs(t, wf)
	if _, ok := jobs["scan"]; ok {
		t.Error("ci-next.yml must not define a scan job")
	}
	for id, rawJob := range jobs {
		if id == "ci-required" {
			continue
		}
		if !strings.HasPrefix(id, "next-") {
			t.Errorf("staging job id %q must start with next-", id)
		}
		job := asMap(t, rawJob, label+".jobs."+id)
		visible := id
		if rawName, ok := job["name"]; ok {
			visible = asString(t, rawName, label+".jobs."+id+".name")
		}
		if visible != id {
			t.Errorf("staging job id/visible name mismatch: id=%q name=%q", id, visible)
		}
		if !strings.HasPrefix(visible, "next-") {
			t.Errorf("staging job visible name %q must start with next-", visible)
		}
	}

	selector := workflowJob(t, wf, "next-changes")
	selectorName := asString(t, selector["name"], "next-changes.name")
	if selectorName != "next-changes" {
		t.Errorf("next-changes visible name = %q", selectorName)
	}
	selectorSteps := jobSteps(t, selector, "next-changes")
	checkout := findStepByUsesPrefix(t, selectorSteps, "actions/checkout@", "next-changes")
	if fetchDepth, ok := asMap(t, checkout["with"], "next-changes.checkout.with")["fetch-depth"]; !ok || fmt.Sprint(fetchDepth) != "0" {
		t.Errorf("next-changes checkout fetch-depth = %v, want 0", fetchDepth)
	}
	assertCheckoutNoPersistence(t, selector, "next-changes")
	foundSelectorScript := false
	for _, step := range selectorSteps {
		if strings.Contains(stepRun(step), ".github/scripts/ci_scope.py") {
			foundSelectorScript = true
		}
	}
	if !foundSelectorScript {
		t.Error("next-changes does not invoke .github/scripts/ci_scope.py")
	}
	outputsRaw, ok := selector["outputs"]
	if !ok {
		t.Fatal("next-changes missing outputs")
	}
	outputs := asMap(t, outputsRaw, "next-changes.outputs")
	scopeOutput, ok := outputs["scope"]
	if !ok || !strings.Contains(fmt.Sprint(scopeOutput), "steps.scope.outputs.scope") {
		t.Errorf("next-changes outputs.scope = %v, want steps.scope.outputs.scope", scopeOutput)
	}

	// Legacy workflows remain present and untouched by this additive stage.
	legacyExpectations := map[string][]string{
		"ci.yml":            {"lint", "security", "bridge-typecheck", "test-build", "tui-build", "desktop-rune"},
		"golangci-lint.yml": {"golangci"},
		"govulncheck.yml":   {"govulncheck"},
		"gitleaks.yml":      {"scan"},
	}
	for file, expectedJobs := range legacyExpectations {
		legacy, _ := loadWorkflow(t, file)
		legacyJobs := workflowJobs(t, legacy)
		for _, jobID := range expectedJobs {
			if _, ok := legacyJobs[jobID]; !ok {
				t.Errorf("%s: legacy job %q missing during staging", file, jobID)
			}
		}
	}
	assertUniqueWorkflowIdentities(t)
}

func jobNeeds(t *testing.T, job map[string]any, label string) []string {
	t.Helper()
	raw, ok := job["needs"]
	if !ok {
		return nil
	}
	if single, ok := raw.(string); ok {
		return []string{single}
	}
	return stringItems(t, raw, label+".needs")
}

func assertSelectionCondition(t *testing.T, job map[string]any, key, label string) {
	t.Helper()
	if !containsString(jobNeeds(t, job, label), "next-changes") {
		t.Errorf("%s: needs must include next-changes", label)
	}
	raw, ok := job["if"]
	if !ok {
		t.Fatalf("%s: missing if condition", label)
	}
	condition := asString(t, raw, label+".if")
	for _, want := range []string{
		"needs.next-changes.result == 'success'",
		"fromJSON(needs.next-changes.outputs.scope).selection['" + key + "']",
		"== true",
	} {
		if !strings.Contains(condition, want) {
			t.Errorf("%s: condition %q missing %q", label, condition, want)
		}
	}
}

func assertExactVersionFields(t *testing.T, v any, label string) {
	t.Helper()
	exact := regexp.MustCompile(`^v?\d+\.\d+\.\d+$`)
	switch typed := v.(type) {
	case map[string]any:
		for key, value := range typed {
			if key == "go-version" || key == "node-version" || key == "toolchain" || key == "version" {
				text, ok := value.(string)
				if !ok {
					t.Errorf("%s.%s: version must be a string, got %T", label, key, value)
				} else if !exact.MatchString(text) {
					t.Errorf("%s.%s = %q, want exact pinned version", label, key, text)
				}
			}
			assertExactVersionFields(t, value, label+"."+key)
		}
	case []any:
		for i, item := range typed {
			assertExactVersionFields(t, item, fmt.Sprintf("%s[%d]", label, i))
		}
	}
}

func assertNoLatestReferences(t *testing.T, raw, label string) {
	t.Helper()
	if strings.Contains(strings.ToLower(raw), "@latest") {
		t.Errorf("%s: @latest is forbidden", label)
	}
	if regexp.MustCompile(`(?im)\b(go-version|node-version|version)\s*:\s*['"]?latest['"]?\s*$`).MatchString(raw) {
		t.Errorf("%s: floating latest version is forbidden", label)
	}
}

func assertCachesReviewed(t *testing.T, wf map[string]any, label string) {
	t.Helper()
	jobs := workflowJobs(t, wf)
	versionInKey := regexp.MustCompile(`v?\d+\.\d+\.\d+`)
	lockInKey := regexp.MustCompile(`hashFiles\([^)]*(go\.sum|package-lock\.json|Cargo\.lock)`)
	for id, rawJob := range jobs {
		job := asMap(t, rawJob, label+".jobs."+id)
		for index, step := range jobSteps(t, job, label+".jobs."+id) {
			uses := stepUses(step)
			stepLabel := fmt.Sprintf("%s.jobs.%s.steps[%d]", label, id, index)
			if strings.HasPrefix(uses, "actions/setup-go@") || strings.HasPrefix(uses, "actions/setup-node@") {
				withRaw, ok := step["with"]
				if !ok {
					t.Fatalf("%s: setup step missing with block", stepLabel)
				}
				with := asMap(t, withRaw, stepLabel+".with")
				cache, ok := with["cache"]
				if !ok || cache != false {
					t.Errorf("%s: setup cache = %v, want explicit cache: false", stepLabel, cache)
				}
			}
			if !strings.HasPrefix(uses, "actions/cache@") {
				continue
			}
			withRaw, ok := step["with"]
			if !ok {
				t.Fatalf("%s: cache step missing with block", stepLabel)
			}
			with := asMap(t, withRaw, stepLabel+".with")
			key := asString(t, with["key"], stepLabel+".with.key")
			if !strings.Contains(key, "runner.os") || !lockInKey.MatchString(key) || !versionInKey.MatchString(key) {
				t.Errorf("%s: cache key %q must include runner.os, tool version and lock hash", stepLabel, key)
			}
			path := fmt.Sprint(with["path"])
			for _, forbidden := range []string{"target", "desktop-rune/target", ".cache/go-build", "dist/", "node_modules"} {
				if strings.Contains(path, forbidden) {
					t.Errorf("%s: cache path %q includes forbidden build output %q", stepLabel, path, forbidden)
				}
			}
			restore := fmt.Sprint(with["restore-keys"])
			if !strings.Contains(restore, "runner.os") || !versionInKey.MatchString(restore) {
				t.Errorf("%s: restore-keys %q must stay within the OS/tool version family", stepLabel, restore)
			}
		}
	}
}

func TestOptimizedWorkflowGates(t *testing.T) {
	wf, raw := loadWorkflow(t, "ci-next.yml")
	label := "ci-next.yml"

	assertNoLatestReferences(t, raw, label)
	assertExactVersionFields(t, wf, label)
	assertCachesReviewed(t, wf, label)

	lintJob := workflowJob(t, wf, "next-lint")
	securityJob := workflowJob(t, wf, "next-security")
	testJob := workflowJob(t, wf, "next-test-build")
	assertSelectionCondition(t, lintJob, "lint", "next-lint")
	assertSelectionCondition(t, securityJob, "security", "next-security")
	assertSelectionCondition(t, testJob, "test-build", "next-test-build")

	lintSteps := jobSteps(t, lintJob, "next-lint")
	lintSetup := findStepByUsesPrefix(t, lintSteps, "actions/setup-go@", "next-lint")
	lintWith := asMap(t, lintSetup["with"], "next-lint.setup-go.with")
	if got := asString(t, lintWith["go-version"], "next-lint.go-version"); got != "1.27.0" {
		t.Errorf("next-lint go-version = %q, want 1.27.0", got)
	}
	lintAction := findStepByUsesPrefix(t, lintSteps, "golangci/golangci-lint-action@", "next-lint")
	lintActionWith := asMap(t, lintAction["with"], "next-lint.lint-action.with")
	if got := asString(t, lintActionWith["version"], "next-lint.lint.version"); got != "v2.13.2" {
		t.Errorf("golangci-lint version = %q, want v2.13.2", got)
	}
	if got := asString(t, lintActionWith["args"], "next-lint.lint.args"); !strings.Contains(got, "--timeout=5m ./...") {
		t.Errorf("golangci-lint args = %q, want --timeout=5m ./...", got)
	}
	if !strings.Contains(raw, "export data") {
		t.Error("ci-next.yml must preserve the export-data compatibility comment")
	}
	assertCheckoutNoPersistence(t, lintJob, "next-lint")

	securitySteps := jobSteps(t, securityJob, "next-security")
	securitySetup := findStepByUsesPrefix(t, securitySteps, "actions/setup-go@", "next-security")
	securityWith := asMap(t, securitySetup["with"], "next-security.setup-go.with")
	if got := asString(t, securityWith["go-version"], "next-security.go-version"); got != "1.27.4" {
		t.Errorf("next-security go-version = %q, want 1.27.4", got)
	}
	var gosecInstall, gosecRun, govulnRun string
	for _, step := range securitySteps {
		run := stepRun(step)
		if strings.Contains(run, "go install") && strings.Contains(run, "gosec") {
			gosecInstall = run
		}
		if strings.HasPrefix(strings.TrimSpace(run), "gosec ") {
			gosecRun = run
		}
		if strings.Contains(run, "govulncheck") {
			govulnRun = run
		}
	}
	if !regexp.MustCompile(`gosec@v\d+\.\d+\.\d+`).MatchString(gosecInstall) {
		t.Errorf("gosec install must pin an exact version, got %q", gosecInstall)
	}
	const gosecRules = "gosec -include=G401,G402,G404,G501,G502,G503,G504,G505,G506,G507,G601,G602 ./..."
	if gosecRun != gosecRules {
		t.Errorf("gosec run = %q, want %q", gosecRun, gosecRules)
	}
	if !regexp.MustCompile(`govulncheck@v\d+\.\d+\.\d+`).MatchString(govulnRun) {
		t.Errorf("govulncheck must pin an exact version, got %q", govulnRun)
	}
	assertCheckoutNoPersistence(t, securityJob, "next-security")

	testSteps := jobSteps(t, testJob, "next-test-build")
	var testRuns []string
	for _, step := range testSteps {
		testRuns = append(testRuns, stepRun(step))
	}
	joinedRuns := strings.Join(testRuns, "\n")
	for _, want := range []string{
		"go test -coverprofile=coverage.out ./...",
		"go test -race ./internal/pipeline ./internal/telegram ./internal/bridge",
		"go tool cover -func=coverage.out",
		`go build -trimpath -ldflags "-s -w" -o ./build/aurelia ./cmd/aurelia`,
	} {
		if !strings.Contains(joinedRuns, want) {
			t.Errorf("next-test-build commands missing %q:\n%s", want, joinedRuns)
		}
	}
	testSetup := findStepByUsesPrefix(t, testSteps, "actions/setup-go@", "next-test-build")
	testWith := asMap(t, testSetup["with"], "next-test-build.setup-go.with")
	if got := asString(t, testWith["go-version"], "next-test-build.go-version"); got != "1.27.4" {
		t.Errorf("next-test-build go-version = %q, want 1.27.4", got)
	}
	assertCheckoutNoPersistence(t, testJob, "next-test-build")

	lintActionCount := 0
	govulnStepCount := 0
	for id, rawJob := range workflowJobs(t, wf) {
		job := asMap(t, rawJob, label+".jobs."+id)
		for _, step := range jobSteps(t, job, label+".jobs."+id) {
			uses := stepUses(step)
			if strings.HasPrefix(uses, "golangci/golangci-lint-action@") {
				lintActionCount++
				if id != "next-lint" {
					t.Errorf("golangci-lint action found in unexpected job %s", id)
				}
			}
			if strings.Contains(stepRun(step), "govulncheck") {
				govulnStepCount++
				if id != "next-security" {
					t.Errorf("govulncheck found in unexpected job %s", id)
				}
			}
		}
	}
	if lintActionCount != 1 {
		t.Errorf("ci-next.yml has %d golangci-lint actions, want exactly 1", lintActionCount)
	}
	if govulnStepCount != 1 {
		t.Errorf("ci-next.yml has %d govulncheck steps, want exactly 1", govulnStepCount)
	}
}

var expectedTUITargets = map[string][2]string{
	"next-tui-linux-amd64":  {"linux", "amd64"},
	"next-tui-linux-arm64":  {"linux", "arm64"},
	"next-tui-darwin-amd64": {"darwin", "amd64"},
	"next-tui-darwin-arm64": {"darwin", "arm64"},
}

func tuiTargetProblems(jobs map[string]any) []string {
	var problems []string
	seenPair := map[string]string{}
	pairJob := map[string]string{}
	for id, rawJob := range jobs {
		if !strings.HasPrefix(id, "next-tui-") {
			continue
		}
		job, ok := rawJob.(map[string]any)
		if !ok {
			problems = append(problems, fmt.Sprintf("%s is not a job mapping", id))
			continue
		}
		stepsRaw, _ := job["steps"].([]any)
		found := false
		for _, rawStep := range stepsRaw {
			step, ok := rawStep.(map[string]any)
			if !ok {
				continue
			}
			run, _ := step["run"].(string)
			if !strings.Contains(run, ".github/scripts/build_tui.sh") {
				continue
			}
			env, _ := step["env"].(map[string]any)
			goos, _ := env["GOOS"].(string)
			goarch, _ := env["GOARCH"].(string)
			if goos == "" || goarch == "" {
				problems = append(problems, fmt.Sprintf("%s build_tui.sh step missing GOOS/GOARCH env", id))
				continue
			}
			found = true
			pair := goos + "/" + goarch
			if previous, exists := seenPair[pair]; exists {
				problems = append(problems, fmt.Sprintf("duplicate TUI target %s in %s and %s", pair, previous, id))
			} else {
				seenPair[pair] = id
			}
			pairJob[pair] = id
		}
		if !found {
			problems = append(problems, fmt.Sprintf("%s does not invoke common build_tui.sh with GOOS/GOARCH", id))
		}
	}
	for id, target := range expectedTUITargets {
		pair := target[0] + "/" + target[1]
		owner, ok := pairJob[pair]
		if !ok {
			problems = append(problems, fmt.Sprintf("missing TUI target %s for %s", pair, id))
			continue
		}
		if owner != id {
			problems = append(problems, fmt.Sprintf("TUI target %s assigned to %s, want %s", pair, owner, id))
		}
		if _, ok := jobs[id]; !ok {
			problems = append(problems, fmt.Sprintf("missing TUI job id %s", id))
		}
	}
	if len(pairJob) != len(expectedTUITargets) {
		problems = append(problems, fmt.Sprintf("expected %d unique TUI target pairs, got %d", len(expectedTUITargets), len(pairJob)))
	}
	return problems
}

func syntheticTUIJob(goos, goarch string) map[string]any {
	return map[string]any{
		"name": "next-tui-test",
		"steps": []any{
			map[string]any{
				"run": "bash .github/scripts/build_tui.sh",
				"env": map[string]any{"GOOS": goos, "GOARCH": goarch},
			},
		},
	}
}

func assertNoMatrixAggregate(t *testing.T, wf map[string]any, raw, label string) {
	t.Helper()
	if strings.Contains(strings.ToLower(raw), "matrix") {
		t.Errorf("%s: matrix-based TUI aggregate is forbidden", label)
	}
	jobs := workflowJobs(t, wf)
	for id, rawJob := range jobs {
		job := asMap(t, rawJob, label+".jobs."+id)
		if _, ok := job["strategy"]; ok {
			t.Errorf("%s: job %s defines a strategy/matrix", label, id)
		}
	}
	if _, ok := jobs["tui-build"]; ok {
		t.Error("ci-next.yml must not define an aggregate tui-build job")
	}
}

func TestOptimizedWorkflowPlatforms(t *testing.T) {
	wf, raw := loadWorkflow(t, "ci-next.yml")
	label := "ci-next.yml"

	assertNoLatestReferences(t, raw, label)
	assertExactVersionFields(t, wf, label)
	assertCachesReviewed(t, wf, label)
	assertNoMatrixAggregate(t, wf, raw, label)

	bridgeJob := workflowJob(t, wf, "next-bridge-typecheck")
	assertSelectionCondition(t, bridgeJob, "bridge-typecheck", "next-bridge-typecheck")
	assertCheckoutNoPersistence(t, bridgeJob, "next-bridge-typecheck")
	bridgeSteps := jobSteps(t, bridgeJob, "next-bridge-typecheck")
	nodeSetup := findStepByUsesPrefix(t, bridgeSteps, "actions/setup-node@", "next-bridge-typecheck")
	nodeWith := asMap(t, nodeSetup["with"], "next-bridge-typecheck.setup-node.with")
	if got := asString(t, nodeWith["node-version"], "next-bridge-typecheck.node-version"); got != "26.14.0" {
		t.Errorf("next-bridge-typecheck node-version = %q, want 26.14.0", got)
	}
	bridgeRuns := ""
	for _, step := range bridgeSteps {
		bridgeRuns += stepRun(step) + "\n"
	}
	for _, want := range []string{
		"npm ci",
		"npm run typecheck",
		"npm run build",
		"npm test",
		"git diff --stat --exit-code bridge/bundle.js internal/bridge/bundle.js",
	} {
		if !strings.Contains(bridgeRuns, want) {
			t.Errorf("next-bridge-typecheck missing command %q:\n%s", want, bridgeRuns)
		}
	}

	runeJob := workflowJob(t, wf, "next-desktop-rune")
	assertSelectionCondition(t, runeJob, "desktop-rune", "next-desktop-rune")
	assertCheckoutNoPersistence(t, runeJob, "next-desktop-rune")
	runeSteps := jobSteps(t, runeJob, "next-desktop-rune")
	rustSetup := findStepByUsesPrefix(t, runeSteps, "dtolnay/rust-toolchain@", "next-desktop-rune")
	rustWith := asMap(t, rustSetup["with"], "next-desktop-rune.rust.with")
	if got := asString(t, rustWith["toolchain"], "next-desktop-rune.toolchain"); got != "1.100.1" {
		t.Errorf("next-desktop-rune rust toolchain = %q, want 1.100.1", got)
	}
	runeRuns := ""
	for _, step := range runeSteps {
		runeRuns += stepRun(step) + "\n"
	}
	for _, want := range []string{
		"cargo test --locked --manifest-path desktop-rune/Cargo.toml",
		"cargo test --manifest-path desktop-rune/crates/aurelia-ipc/Cargo.toml",
	} {
		if !strings.Contains(runeRuns, want) {
			t.Errorf("next-desktop-rune missing command %q:\n%s", want, runeRuns)
		}
	}
	cargoCache := findStepByUsesPrefix(t, runeSteps, "actions/cache@", "next-desktop-rune")
	cargoWith := asMap(t, cargoCache["with"], "next-desktop-rune.cache.with")
	cargoKey := asString(t, cargoWith["key"], "next-desktop-rune.cache.key")
	for _, want := range []string{
		"runner.os",
		"1.100.1",
		"hashFiles('desktop-rune/Cargo.lock'",
		"desktop-rune/crates/aurelia-ipc/Cargo.toml",
	} {
		if !strings.Contains(cargoKey, want) {
			t.Errorf("next-desktop-rune cargo cache key %q missing %q", cargoKey, want)
		}
	}
	if runsOn := asString(t, runeJob["runs-on"], "next-desktop-rune.runs-on"); !strings.HasPrefix(runsOn, "macos") {
		t.Errorf("next-desktop-rune runs-on = %q, want macOS runner", runsOn)
	}

	jobs := workflowJobs(t, wf)
	if problems := tuiTargetProblems(jobs); len(problems) > 0 {
		t.Fatalf("TUI target contract problems: %v", problems)
	}

	missingJob := map[string]any{}
	validJobs := map[string]any{}
	for id, target := range expectedTUITargets {
		validJobs[id] = syntheticTUIJob(target[0], target[1])
	}
	for id, rawJob := range validJobs {
		if id != "next-tui-linux-arm64" {
			missingJob[id] = rawJob
		}
	}
	if problems := tuiTargetProblems(missingJob); len(problems) == 0 {
		t.Error("tuiTargetProblems accepted an absent target")
	}
	duplicateJob := map[string]any{}
	for id, target := range expectedTUITargets {
		goos, goarch := target[0], target[1]
		if id == "next-tui-linux-arm64" {
			goos, goarch = "linux", "amd64"
		}
		duplicateJob[id] = syntheticTUIJob(goos, goarch)
	}
	duplicateProblems := tuiTargetProblems(duplicateJob)
	if len(duplicateProblems) == 0 || !strings.Contains(strings.Join(duplicateProblems, ";"), "duplicate TUI target") {
		t.Errorf("tuiTargetProblems did not reject duplicate target: %v", duplicateProblems)
	}

	buildScriptBytes, err := os.ReadFile(filepath.Join(repoRoot(t), ".github", "scripts", "build_tui.sh"))
	if err != nil {
		t.Fatalf("read build_tui.sh: %v", err)
	}
	buildScript := string(buildScriptBytes)
	for _, want := range []string{"GOOS", "GOARCH", "./cmd/aurelia-tui"} {
		if !strings.Contains(buildScript, want) {
			t.Errorf("build_tui.sh missing %q", want)
		}
	}

	for id := range expectedTUITargets {
		job := workflowJob(t, wf, id)
		assertSelectionCondition(t, job, "tui", id)
		assertCheckoutNoPersistence(t, job, id)
		steps := jobSteps(t, job, id)
		buildInvocations := 0
		reachedUpload := false
		for _, step := range steps {
			if strings.Contains(stepRun(step), ".github/scripts/build_tui.sh") {
				buildInvocations++
			}
			if strings.HasPrefix(stepUses(step), "actions/upload-artifact@") {
				reachedUpload = true
				condition := asString(t, step["if"], id+".upload.if")
				for _, want := range []string{
					"github.event_name == 'release'",
					"github.event_name == 'workflow_dispatch'",
					"github.event_name == 'push'",
					"startsWith(github.ref, 'refs/tags/v')",
				} {
					if !strings.Contains(condition, want) {
						t.Errorf("%s upload condition %q missing %q", id, condition, want)
					}
				}
			}
		}
		if buildInvocations != 1 {
			t.Errorf("%s must invoke .github/scripts/build_tui.sh exactly once, got %d", id, buildInvocations)
		}
		if !reachedUpload {
			t.Errorf("%s has no restricted release/tag/manual artifact upload", id)
		}
	}
}

func TestOptimizedWorkflowAggregator(t *testing.T) {
	wf, raw := loadWorkflow(t, "ci-next.yml")
	label := "ci-next.yml"

	job := workflowJob(t, wf, "ci-required")
	if name := asString(t, job["name"], "ci-required.name"); name != "ci-required" {
		t.Errorf("ci-required visible name = %q, want ci-required", name)
	}
	for id, rawJob := range workflowJobs(t, wf) {
		if id == "ci-required" {
			continue
		}
		if !strings.HasPrefix(id, "next-") {
			t.Errorf("only ci-required may lack the next- prefix, got job %q", id)
		}
		otherName := id
		otherJob := asMap(t, rawJob, label+".jobs."+id)
		if rawName, ok := otherJob["name"]; ok {
			otherName = asString(t, rawName, label+".jobs."+id+".name")
		}
		if !strings.HasPrefix(otherName, "next-") {
			t.Errorf("staging job %q visible name %q must start next-", id, otherName)
		}
	}

	condition, ok := job["if"]
	if !ok {
		t.Fatal("ci-required missing if: always()")
	}
	if got := strings.TrimSpace(asString(t, condition, "ci-required.if")); got != "always()" {
		t.Errorf("ci-required if = %q, want always()", got)
	}

	wantNeeds := []string{
		"next-changes",
		"next-lint",
		"next-security",
		"next-test-build",
		"next-bridge-typecheck",
		"next-desktop-rune",
		"next-tui-linux-amd64",
		"next-tui-linux-arm64",
		"next-tui-darwin-amd64",
		"next-tui-darwin-arm64",
	}
	gotNeeds := jobNeeds(t, job, "ci-required")
	if len(gotNeeds) != len(wantNeeds) {
		t.Errorf("ci-required needs = %v, want exactly %v", gotNeeds, wantNeeds)
	}
	seen := map[string]bool{}
	for _, id := range gotNeeds {
		if seen[id] {
			t.Errorf("ci-required needs contains duplicate %q", id)
		}
		seen[id] = true
	}
	for _, id := range wantNeeds {
		if !seen[id] {
			t.Errorf("ci-required needs missing %q", id)
		}
	}
	for _, id := range gotNeeds {
		if !containsString(wantNeeds, id) {
			t.Errorf("ci-required needs contains unexpected %q", id)
		}
	}

	assertWorkflowPermissionsReadOnly(t, wf, label)
	assertCheckoutNoPersistence(t, job, "ci-required")
	assertNoRepositorySecrets(t, raw, label, false)
	assertNoContinueOnError(t, raw, label)
	if strings.Contains(raw, "scan:") || strings.Contains(raw, "name: scan") {
		t.Error("ci-next.yml must not define scan")
	}

	steps := jobSteps(t, job, "ci-required")
	var verifyStep map[string]any
	for _, step := range steps {
		if strings.Contains(stepRun(step), ".github/scripts/ci_required.py") {
			verifyStep = step
			break
		}
	}
	if verifyStep == nil {
		t.Fatal("ci-required does not invoke .github/scripts/ci_required.py")
	}
	run := stepRun(verifyStep)
	if !strings.Contains(run, "--profile next") {
		t.Errorf("ci-required run = %q, want --profile next", run)
	}
	env := stepEnv(t, verifyStep, "ci-required.verify")
	needsExpr, ok := env["NEEDS_JSON"]
	if !ok || !strings.Contains(fmt.Sprint(needsExpr), "toJSON(needs)") {
		t.Errorf("ci-required NEEDS_JSON = %v, want toJSON(needs)", needsExpr)
	}
	selectionExpr, ok := env["SELECTION_JSON"]
	if !ok || !strings.Contains(fmt.Sprint(selectionExpr), "needs.next-changes.outputs.scope") {
		t.Errorf("ci-required SELECTION_JSON = %v, want selector output", selectionExpr)
	}

	scriptBytes, err := os.ReadFile(filepath.Join(repoRoot(t), ".github", "scripts", "ci_required.py"))
	if err != nil {
		t.Fatalf("read ci_required.py: %v", err)
	}
	if !strings.Contains(string(scriptBytes), "next-lint") || !strings.Contains(string(scriptBytes), "next-tui-darwin-arm64") {
		t.Error("ci_required.py does not contain the next profile mapping")
	}
	assertUniqueWorkflowIdentities(t)
}

func TestGitleaksWorkflowContract(t *testing.T) {
	wf, raw := loadWorkflow(t, "gitleaks.yml")
	if !strings.HasSuffix(raw, "\n") {
		t.Error("gitleaks.yml must end with a trailing newline")
	}
	label := "gitleaks.yml"

	assertSupportedTriggers(t, wf, label)
	if strings.Contains(raw, "pull_request_target") {
		t.Error("gitleaks.yml contains pull_request_target")
	}
	assertWorkflowPermissionsReadOnly(t, wf, label)
	rootPermissions := asMap(t, wf["permissions"], "gitleaks.permissions")
	if got := fmt.Sprint(rootPermissions["contents"]); got != "read" {
		t.Errorf("gitleaks permissions.contents = %q, want read", got)
	}
	if got := fmt.Sprint(rootPermissions["pull-requests"]); got != "read" {
		t.Errorf("gitleaks permissions.pull-requests = %q, want read", got)
	}
	assertPRConcurrency(t, wf, label)
	assertPinnedActions(t, raw, label)
	assertNoContinueOnError(t, raw, label)
	assertNoSelfHosted(t, raw, label)
	assertNoRepositorySecrets(t, raw, label, true)
	if !strings.Contains(raw, "secrets.GITHUB_TOKEN") {
		t.Error("gitleaks.yml must pass the automatic GITHUB_TOKEN")
	}

	jobs := workflowJobs(t, wf)
	if len(jobs) != 1 {
		t.Errorf("gitleaks.yml must define only the scan job, got %v", sortedKeys(jobs))
	}
	scan, ok := jobs["scan"]
	if !ok {
		t.Fatal("gitleaks.yml missing scan job")
	}
	scanJob := asMap(t, scan, "gitleaks.scan")
	if name := asString(t, scanJob["name"], "gitleaks.scan.name"); name != "scan" {
		t.Errorf("gitleaks scan visible name = %q, want scan", name)
	}
	if _, hasIf := scanJob["if"]; hasIf {
		t.Error("gitleaks scan job must not have an if skip condition")
	}
	if _, hasNeeds := scanJob["needs"]; hasNeeds {
		t.Error("gitleaks scan job must not depend on needs")
	}

	steps := jobSteps(t, scanJob, "gitleaks.scan")
	for _, step := range steps {
		if _, hasIf := step["if"]; hasIf {
			t.Errorf("gitleaks step %q must not have a skip condition", stepName(step))
		}
	}
	checkout := findStepByUsesPrefix(t, steps, "actions/checkout@", "gitleaks.scan")
	checkoutWith := asMap(t, checkout["with"], "gitleaks.scan.checkout.with")
	if got := fmt.Sprint(checkoutWith["fetch-depth"]); got != "0" {
		t.Errorf("gitleaks checkout fetch-depth = %q, want 0", got)
	}
	if persist, ok := checkoutWith["persist-credentials"]; !ok || persist != false {
		t.Errorf("gitleaks checkout persist-credentials = %v, want false", persist)
	}
	scanStep := findStepByUsesPrefix(t, steps, "gitleaks/gitleaks-action@", "gitleaks.scan")
	env := stepEnv(t, scanStep, "gitleaks.scan.step")
	token, ok := env["GITHUB_TOKEN"]
	if !ok || asString(t, token, "gitleaks.scan.env.GITHUB_TOKEN") != "${{ secrets.GITHUB_TOKEN }}" {
		t.Errorf("gitleaks GITHUB_TOKEN env = %v, want ${{ secrets.GITHUB_TOKEN }}", token)
	}

	count := 0
	for _, identity := range allWorkflowJobIdentities(t) {
		if identity.id == "scan" || identity.name == "scan" {
			count++
			if identity.workflow != "gitleaks.yml" || identity.id != "scan" || identity.name != "scan" {
				t.Errorf("scan identity found in unexpected place: %+v", identity)
			}
		}
	}
	if count != 1 {
		t.Errorf("found %d scan job identities, want exactly 1 in gitleaks.yml", count)
	}
	for _, file := range []string{"ci.yml", "golangci-lint.yml", "govulncheck.yml", "ci-next.yml"} {
		other, _ := loadWorkflow(t, file)
		if _, ok := workflowJobs(t, other)["scan"]; ok {
			t.Errorf("%s must not define a scan job", file)
		}
	}
}
