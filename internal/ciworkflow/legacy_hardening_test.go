package ciworkflow

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var legacyWorkflowFiles = []string{"ci.yml", "golangci-lint.yml", "govulncheck.yml"}

var legacyExpectedJobs = map[string][]string{
	"ci.yml":            {"lint", "security", "bridge-typecheck", "test-build", "tui-build", "desktop-rune"},
	"golangci-lint.yml": {"golangci"},
	"govulncheck.yml":   {"govulncheck"},
}

var (
	legacyGosecVersionRE  = regexp.MustCompile(`gosec@(v\d+\.\d+\.\d+)`)
	legacyGovulnVersionRE = regexp.MustCompile(`govulncheck@(v\d+\.\d+\.\d+)`)
)

type legacyToolPins struct {
	lintGoVersion      string
	nonLintGoVersion   string
	golangciVersion    string
	gosecVersion       string
	govulncheckVersion string
	nodeVersion        string
	rustToolchain      string
}

type legacyToolCounts struct {
	setupGo     int
	lintActions int
	setupNodes  int
	rustSetups  int
}

func TestLegacyWorkflowSecurityHardening(t *testing.T) {
	nextWF, _ := loadWorkflow(t, "ci-next.yml")
	nextPins := workflowActionPins(t, nextWF, "ci-next.yml")
	tools := nextToolPins(t, nextWF)
	wantTools := legacyToolPins{
		lintGoVersion:      "1.27.0",
		nonLintGoVersion:   "1.27.5",
		golangciVersion:    "v2.13.2",
		gosecVersion:       "v2.30.0",
		govulncheckVersion: "v1.11.0",
		nodeVersion:        "26.14.0",
		rustToolchain:      "1.100.1",
	}
	if tools != wantTools {
		t.Fatalf("ci-next.yml tool pins drifted: got %+v, want %+v", tools, wantTools)
	}

	for _, file := range legacyWorkflowFiles {
		wf, raw := loadWorkflow(t, file)
		label := file
		if !strings.HasSuffix(raw, "\n") {
			t.Errorf("%s must end with a trailing newline", label)
		}
		assertLegacyTriggersAndName(t, wf, raw, label)
		assertWorkflowPermissionsReadOnly(t, wf, label)
		assertLegacyMinimumPermissions(t, wf, label)
		assertNoRepositorySecrets(t, raw, label, false)
		assertNoContinueOnError(t, raw, label)
		assertNoSelfHosted(t, raw, label)
		assertNoLatestReferences(t, raw, label)
		assertExactVersionFields(t, wf, label)
		assertPinnedActions(t, raw, label)
		assertLegacyJobsPreserved(t, wf, label)
		assertLegacyCheckoutsNoPersistence(t, wf, label)

		legacyPins := workflowActionPins(t, wf, label)
		problems := legacyActionPinProblems(legacyPins, nextPins)
		for _, problem := range problems {
			t.Errorf("%s: %s", label, problem)
		}
		assertLegacyToolPins(t, wf, label, tools)
	}
}

func TestLegacyActionPinDivergenceRejected(t *testing.T) {
	nextPins := map[string]string{
		"actions/checkout": strings.Repeat("a", 40),
		"actions/setup-go": strings.Repeat("b", 40),
	}
	cases := []struct {
		name   string
		legacy map[string]string
		want   string
	}{
		{
			name: "mismatched pin",
			legacy: map[string]string{
				"actions/checkout": strings.Repeat("c", 40),
				"actions/setup-go": strings.Repeat("b", 40),
			},
			want: "actions/checkout pin",
		},
		{
			name: "pin missing from next",
			legacy: map[string]string{
				"actions/upload-artifact": strings.Repeat("d", 40),
			},
			want: "absent from ci-next.yml",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			problems := legacyActionPinProblems(tc.legacy, nextPins)
			if len(problems) == 0 || !strings.Contains(strings.Join(problems, "; "), tc.want) {
				t.Fatalf("problems = %v, want mention of %q", problems, tc.want)
			}
		})
	}
}

func assertLegacyTriggersAndName(t *testing.T, wf map[string]any, raw, label string) {
	t.Helper()
	if got := asString(t, wf["name"], label+".name"); got != strings.TrimSuffix(label, ".yml") {
		t.Errorf("%s: workflow name = %q, want %q", label, got, strings.TrimSuffix(label, ".yml"))
	}
	if strings.Contains(raw, "pull_request_target") {
		t.Errorf("%s: pull_request_target is forbidden", label)
	}
	assertTriggersNoPathFilters(t, wf, label)
	triggers := workflowTriggers(t, wf)
	if len(triggers) != 2 {
		t.Errorf("%s: triggers = %v, want only pull_request and push", label, sortedKeys(triggers))
	}
	if _, ok := triggers["pull_request"]; !ok {
		t.Errorf("%s: missing pull_request trigger", label)
	}
	pushRaw, ok := triggers["push"]
	if !ok {
		t.Fatalf("%s: missing push trigger", label)
	}
	push := asMap(t, pushRaw, label+".on.push")
	if len(push) != 1 {
		t.Errorf("%s: push trigger keys = %v, want only branches", label, sortedKeys(push))
	}
	branches := stringItems(t, push["branches"], label+".on.push.branches")
	if len(branches) != 1 || branches[0] != "main" {
		t.Errorf("%s: push branches = %v, want [main]", label, branches)
	}
}

func assertLegacyMinimumPermissions(t *testing.T, wf map[string]any, label string) {
	t.Helper()
	perms := asMap(t, wf["permissions"], label+".permissions")
	if len(perms) != 1 {
		t.Errorf("%s: workflow permissions = %v, want only contents: read", label, perms)
	}
	if got := fmt.Sprint(perms["contents"]); got != "read" {
		t.Errorf("%s: permissions.contents = %q, want read", label, got)
	}
}

func assertLegacyJobsPreserved(t *testing.T, wf map[string]any, label string) {
	t.Helper()
	jobs := workflowJobs(t, wf)
	want := append([]string(nil), legacyExpectedJobs[label]...)
	got := sortedKeys(jobs)
	sort.Strings(want)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("%s: job ids = %v, want %v", label, got, want)
	}
	for id, rawJob := range jobs {
		job := asMap(t, rawJob, label+".jobs."+id)
		if _, ok := job["name"]; ok {
			t.Errorf("%s: legacy job %q must not override its visible name", label, id)
		}
		if _, ok := job["if"]; ok {
			t.Errorf("%s: legacy job %q must not be skipped", label, id)
		}
		if _, ok := job["strategy"]; ok && id != "tui-build" {
			t.Errorf("%s: legacy job %q unexpectedly has a strategy", label, id)
		}
		for index, step := range jobSteps(t, job, label+".jobs."+id) {
			if _, ok := step["if"]; ok {
				t.Errorf("%s: legacy job %q step %d must not be skipped", label, id, index)
			}
		}
	}
}

func assertLegacyCheckoutsNoPersistence(t *testing.T, wf map[string]any, label string) {
	t.Helper()
	for id, rawJob := range workflowJobs(t, wf) {
		job := asMap(t, rawJob, label+".jobs."+id)
		checkouts := 0
		for index, step := range jobSteps(t, job, label+".jobs."+id) {
			if !strings.HasPrefix(stepUses(step), "actions/checkout@") {
				continue
			}
			checkouts++
			stepLabel := fmt.Sprintf("%s.jobs.%s.steps[%d]", label, id, index)
			withRaw, ok := step["with"]
			if !ok {
				t.Fatalf("%s: checkout missing with block", stepLabel)
			}
			with := asMap(t, withRaw, stepLabel+".with")
			if persist, ok := with["persist-credentials"]; !ok || persist != false {
				t.Errorf("%s: checkout persist-credentials = %v, want false", stepLabel, persist)
			}
			for key := range with {
				if key != "persist-credentials" {
					t.Errorf("%s: unexpected checkout with key %q", stepLabel, key)
				}
			}
		}
		if checkouts == 0 {
			t.Errorf("%s: job %q has no checkout step", label, id)
		}
	}
}

func workflowActionPins(t *testing.T, wf map[string]any, label string) map[string]string {
	t.Helper()
	pins := map[string]string{}
	for id, rawJob := range workflowJobs(t, wf) {
		job := asMap(t, rawJob, label+".jobs."+id)
		for _, step := range jobSteps(t, job, label+".jobs."+id) {
			uses := stepUses(step)
			if uses == "" || strings.HasPrefix(uses, "./") {
				continue
			}
			repo, ref, ok := strings.Cut(uses, "@")
			if !ok || !actionSHA40RE.MatchString(ref) {
				t.Fatalf("%s.jobs.%s: action %q is not pinned to a full 40-char SHA", label, id, uses)
			}
			if previous, exists := pins[repo]; exists && previous != ref {
				t.Fatalf("%s: conflicting pins for action %s: %s and %s", label, repo, previous, ref)
			}
			pins[repo] = ref
		}
	}
	return pins
}

func legacyActionPinProblems(legacy, next map[string]string) []string {
	var problems []string
	repos := make([]string, 0, len(legacy))
	for repo := range legacy {
		repos = append(repos, repo)
	}
	sort.Strings(repos)
	for _, repo := range repos {
		nextSHA, ok := next[repo]
		if !ok {
			problems = append(problems, fmt.Sprintf("action %s pin %s is absent from ci-next.yml", repo, legacy[repo]))
			continue
		}
		if legacy[repo] != nextSHA {
			problems = append(problems, fmt.Sprintf("action %s pin = %s, want ci-next.yml pin %s", repo, legacy[repo], nextSHA))
		}
	}
	return problems
}

func nextToolPins(t *testing.T, wf map[string]any) legacyToolPins {
	t.Helper()

	lintSteps := jobSteps(t, workflowJob(t, wf, "next-lint"), "next-lint")
	lintSetup := findStepByUsesPrefix(t, lintSteps, "actions/setup-go@", "next-lint")
	lintWith := asMap(t, lintSetup["with"], "next-lint.setup-go.with")
	lintAction := findStepByUsesPrefix(t, lintSteps, "golangci/golangci-lint-action@", "next-lint")
	lintActionWith := asMap(t, lintAction["with"], "next-lint.lint-action.with")

	securitySteps := jobSteps(t, workflowJob(t, wf, "next-security"), "next-security")
	securitySetup := findStepByUsesPrefix(t, securitySteps, "actions/setup-go@", "next-security")
	securityWith := asMap(t, securitySetup["with"], "next-security.setup-go.with")
	securityRuns := joinedStepRuns(securitySteps)
	gosecMatch := legacyGosecVersionRE.FindStringSubmatch(securityRuns)
	if gosecMatch == nil {
		t.Fatal("ci-next.yml next-security has no pinned gosec install")
	}
	vulnMatch := legacyGovulnVersionRE.FindStringSubmatch(securityRuns)
	if vulnMatch == nil {
		t.Fatal("ci-next.yml next-security has no pinned govulncheck invocation")
	}

	bridgeSteps := jobSteps(t, workflowJob(t, wf, "next-bridge-typecheck"), "next-bridge-typecheck")
	nodeSetup := findStepByUsesPrefix(t, bridgeSteps, "actions/setup-node@", "next-bridge-typecheck")
	nodeWith := asMap(t, nodeSetup["with"], "next-bridge-typecheck.setup-node.with")

	runeSteps := jobSteps(t, workflowJob(t, wf, "next-desktop-rune"), "next-desktop-rune")
	rustSetup := findStepByUsesPrefix(t, runeSteps, "dtolnay/rust-toolchain@", "next-desktop-rune")
	rustWith := asMap(t, rustSetup["with"], "next-desktop-rune.rust-toolchain.with")

	return legacyToolPins{
		lintGoVersion:      asString(t, lintWith["go-version"], "next-lint.go-version"),
		nonLintGoVersion:   asString(t, securityWith["go-version"], "next-security.go-version"),
		golangciVersion:    asString(t, lintActionWith["version"], "next-lint.lint.version"),
		gosecVersion:       gosecMatch[1],
		govulncheckVersion: vulnMatch[1],
		nodeVersion:        asString(t, nodeWith["node-version"], "next-bridge-typecheck.node-version"),
		rustToolchain:      asString(t, rustWith["toolchain"], "next-desktop-rune.toolchain"),
	}
}

func assertLegacyToolPins(t *testing.T, wf map[string]any, label string, tools legacyToolPins) {
	t.Helper()
	counts := legacyToolCounts{}
	for id, rawJob := range workflowJobs(t, wf) {
		job := asMap(t, rawJob, label+".jobs."+id)
		isLintJob := (label == "ci.yml" && id == "lint") || (label == "golangci-lint.yml" && id == "golangci")
		for index, step := range jobSteps(t, job, label+".jobs."+id) {
			stepLabel := fmt.Sprintf("%s.jobs.%s.steps[%d]", label, id, index)
			countLegacyStepToolPin(t, step, stepLabel, isLintJob, tools, &counts)
		}
		assertLegacyJobRunPins(t, label, id, joinedStepRuns(jobSteps(t, job, label+".jobs."+id)), tools)
	}
	assertLegacyToolCounts(t, label, counts)
}

func countLegacyStepToolPin(t *testing.T, step map[string]any, stepLabel string, isLintJob bool, tools legacyToolPins, counts *legacyToolCounts) {
	t.Helper()
	uses := stepUses(step)
	switch {
	case strings.HasPrefix(uses, "actions/setup-go@"):
		counts.setupGo++
		with := asMap(t, step["with"], stepLabel+".with")
		want := tools.nonLintGoVersion
		if isLintJob {
			want = tools.lintGoVersion
		}
		if got := asString(t, with["go-version"], stepLabel+".go-version"); got != want {
			t.Errorf("%s: go-version = %q, want %q aligned with ci-next.yml", stepLabel, got, want)
		}
	case strings.HasPrefix(uses, "golangci/golangci-lint-action@"):
		counts.lintActions++
		if !isLintJob {
			t.Errorf("%s: golangci-lint action found outside a lint job", stepLabel)
		}
		with := asMap(t, step["with"], stepLabel+".with")
		if got := asString(t, with["version"], stepLabel+".version"); got != tools.golangciVersion {
			t.Errorf("%s: golangci-lint version = %q, want %q aligned with ci-next.yml", stepLabel, got, tools.golangciVersion)
		}
	case strings.HasPrefix(uses, "actions/setup-node@"):
		counts.setupNodes++
		with := asMap(t, step["with"], stepLabel+".with")
		if got := asString(t, with["node-version"], stepLabel+".node-version"); got != tools.nodeVersion {
			t.Errorf("%s: node-version = %q, want %q aligned with ci-next.yml", stepLabel, got, tools.nodeVersion)
		}
	case strings.HasPrefix(uses, "dtolnay/rust-toolchain@"):
		counts.rustSetups++
		with := asMap(t, step["with"], stepLabel+".with")
		if got := asString(t, with["toolchain"], stepLabel+".toolchain"); got != tools.rustToolchain {
			t.Errorf("%s: rust toolchain = %q, want %q aligned with ci-next.yml", stepLabel, got, tools.rustToolchain)
		}
	}
}

func assertLegacyJobRunPins(t *testing.T, label, id, runs string, tools legacyToolPins) {
	t.Helper()
	if label == "ci.yml" && id == "security" {
		assertLegacySecurityPins(t, label+"."+id, runs, tools)
	}
	if label == "govulncheck.yml" && id == "govulncheck" {
		assertLegacyGovulncheckPins(t, label+"."+id, runs, tools)
	}
}

func assertLegacySecurityPins(t *testing.T, label, runs string, tools legacyToolPins) {
	t.Helper()
	if !strings.Contains(runs, "go install github.com/securego/gosec/v2/cmd/gosec@"+tools.gosecVersion) {
		t.Errorf("%s: gosec install is not pinned to %s", label, tools.gosecVersion)
	}
	if match := legacyGosecVersionRE.FindStringSubmatch(runs); match == nil || match[1] != tools.gosecVersion {
		t.Errorf("%s: gosec install version = %v, want %s", label, match, tools.gosecVersion)
	}
	if !strings.Contains(runs, "go run golang.org/x/vuln/cmd/govulncheck@"+tools.govulncheckVersion+" ./...") {
		t.Errorf("%s: govulncheck is not pinned to %s", label, tools.govulncheckVersion)
	}
}

func assertLegacyGovulncheckPins(t *testing.T, label, runs string, tools legacyToolPins) {
	t.Helper()
	if !strings.Contains(runs, "go install golang.org/x/vuln/cmd/govulncheck@"+tools.govulncheckVersion) {
		t.Errorf("%s: govulncheck install is not pinned to %s", label, tools.govulncheckVersion)
	}
	if match := legacyGovulnVersionRE.FindStringSubmatch(runs); match == nil || match[1] != tools.govulncheckVersion {
		t.Errorf("%s: govulncheck install version = %v, want %s", label, match, tools.govulncheckVersion)
	}
}

func assertLegacyToolCounts(t *testing.T, label string, got legacyToolCounts) {
	t.Helper()
	wantByFile := map[string]legacyToolCounts{
		"ci.yml":            {setupGo: 4, lintActions: 1, setupNodes: 1, rustSetups: 1},
		"golangci-lint.yml": {setupGo: 1, lintActions: 1},
		"govulncheck.yml":   {setupGo: 1},
	}
	want := wantByFile[label]
	if got != want {
		t.Errorf("%s: tool counts = %+v, want %+v", label, got, want)
	}
}
