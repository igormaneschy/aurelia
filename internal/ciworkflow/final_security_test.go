package ciworkflow

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var (
	finalGosecVersionRE       = regexp.MustCompile(`gosec@(v\d+\.\d+\.\d+)`)
	finalGovulncheckVersionRE = regexp.MustCompile(`govulncheck@(v\d+\.\d+\.\d+)`)
)

type finalToolPins struct {
	lintGoVersion      string
	nonLintGoVersion   string
	golangciVersion    string
	gosecVersion       string
	govulncheckVersion string
	nodeVersion        string
	rustToolchain      string
}

type finalToolCounts struct {
	setupGo     int
	lintActions int
	setupNodes  int
	rustSetups  int
}

func TestFinalWorkflowSecurityHardening(t *testing.T) {
	ciWF, ciRaw := loadWorkflow(t, "ci.yml")
	gitleaksWF, gitleaksRaw := loadWorkflow(t, "gitleaks.yml")
	ciLabel := "ci.yml"

	if !strings.HasSuffix(ciRaw, "\n") {
		t.Error("ci.yml must end with a trailing newline")
	}
	if got := asString(t, ciWF["name"], "ci.yml.name"); got != "ci" {
		t.Errorf("ci.yml name = %q, want ci", got)
	}
	assertSupportedTriggers(t, ciWF, ciLabel)
	if strings.Contains(ciRaw, "pull_request_target") {
		t.Error("ci.yml contains pull_request_target")
	}
	assertWorkflowPermissionsReadOnly(t, ciWF, ciLabel)
	perms := asMap(t, ciWF["permissions"], "ci.yml.permissions")
	if len(perms) != 1 || fmt.Sprint(perms["contents"]) != "read" {
		t.Errorf("ci.yml permissions = %v, want only contents: read", perms)
	}
	assertNoRepositorySecrets(t, ciRaw, ciLabel, false)
	assertNoContinueOnError(t, ciRaw, ciLabel)
	assertNoSelfHosted(t, ciRaw, ciLabel)
	assertNoLatestReferences(t, ciRaw, ciLabel)
	assertExactVersionFields(t, ciWF, ciLabel)
	assertPinnedActions(t, ciRaw, ciLabel)
	assertAllFinalCheckoutsNoPersistence(t, ciWF, ciLabel)
	assertFinalToolPins(t, ciWF, ciLabel)

	ciPins := workflowActionPins(t, ciWF, ciLabel)
	gitleaksPins := workflowActionPins(t, gitleaksWF, "gitleaks.yml")
	for _, problem := range sharedActionPinProblems(ciPins, gitleaksPins) {
		t.Errorf("ci.yml: %s", problem)
	}
	if strings.Contains(gitleaksRaw, "pull_request_target") {
		t.Error("gitleaks.yml contains pull_request_target")
	}
	assertAllFinalCheckoutsNoPersistence(t, gitleaksWF, "gitleaks.yml")
}

func TestSharedActionPinDivergenceRejected(t *testing.T) {
	primary := map[string]string{
		"actions/checkout": strings.Repeat("a", 40),
		"actions/setup-go": strings.Repeat("b", 40),
	}
	secondary := map[string]string{
		"actions/checkout":         strings.Repeat("c", 40),
		"gitleaks/gitleaks-action": strings.Repeat("d", 40),
	}
	problems := sharedActionPinProblems(primary, secondary)
	if len(problems) == 0 || !strings.Contains(strings.Join(problems, "; "), "actions/checkout pin") {
		t.Fatalf("problems = %v, want mention of actions/checkout pin", problems)
	}
	if got := sharedActionPinProblems(map[string]string{"actions/setup-go": strings.Repeat("b", 40)}, secondary); len(got) != 0 {
		t.Fatalf("unexpected problems for disjoint action sets: %v", got)
	}
}

func assertAllFinalCheckoutsNoPersistence(t *testing.T, wf map[string]any, label string) {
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
				if key != "persist-credentials" && key != "fetch-depth" {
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

func sharedActionPinProblems(primary, secondary map[string]string) []string {
	var problems []string
	repos := make([]string, 0, len(primary))
	for repo := range primary {
		repos = append(repos, repo)
	}
	sort.Strings(repos)
	for _, repo := range repos {
		other, ok := secondary[repo]
		if !ok {
			continue
		}
		if primary[repo] != other {
			problems = append(problems, fmt.Sprintf("action %s pin = %s, want shared pin %s", repo, primary[repo], other))
		}
	}
	return problems
}

func assertFinalToolPins(t *testing.T, wf map[string]any, label string) {
	t.Helper()
	tools := finalWorkflowToolPins(t, wf)
	want := finalToolPins{
		lintGoVersion:      "1.27.0",
		nonLintGoVersion:   "1.27.5",
		golangciVersion:    "v2.13.2",
		gosecVersion:       "v2.30.0",
		govulncheckVersion: "v1.11.0",
		nodeVersion:        "26.14.0",
		rustToolchain:      "1.100.1",
	}
	if tools != want {
		t.Fatalf("%s tool pins = %+v, want %+v", label, tools, want)
	}
	counts := finalToolCounts{}
	for id, rawJob := range workflowJobs(t, wf) {
		job := asMap(t, rawJob, label+".jobs."+id)
		isLintJob := id == "lint"
		for index, step := range jobSteps(t, job, label+".jobs."+id) {
			stepLabel := fmt.Sprintf("%s.jobs.%s.steps[%d]", label, id, index)
			countFinalStepToolPin(t, step, stepLabel, isLintJob, tools, &counts)
		}
		assertFinalJobRunPins(t, label, id, joinedStepRuns(jobSteps(t, job, label+".jobs."+id)), tools)
	}
	wantCounts := finalToolCounts{setupGo: 7, lintActions: 1, setupNodes: 1, rustSetups: 1}
	if counts != wantCounts {
		t.Errorf("%s tool counts = %+v, want %+v", label, counts, wantCounts)
	}
}

func finalWorkflowToolPins(t *testing.T, wf map[string]any) finalToolPins {
	t.Helper()
	lintSteps := jobSteps(t, workflowJob(t, wf, "lint"), "lint")
	lintSetup := findStepByUsesPrefix(t, lintSteps, "actions/setup-go@", "lint")
	lintWith := asMap(t, lintSetup["with"], "lint.setup-go.with")
	lintAction := findStepByUsesPrefix(t, lintSteps, "golangci/golangci-lint-action@", "lint")
	lintActionWith := asMap(t, lintAction["with"], "lint.lint-action.with")

	securitySteps := jobSteps(t, workflowJob(t, wf, "security"), "security")
	securitySetup := findStepByUsesPrefix(t, securitySteps, "actions/setup-go@", "security")
	securityWith := asMap(t, securitySetup["with"], "security.setup-go.with")
	securityRuns := joinedStepRuns(securitySteps)
	gosecMatch := finalGosecVersionRE.FindStringSubmatch(securityRuns)
	if gosecMatch == nil {
		t.Fatal("ci.yml security job has no pinned gosec install")
	}
	vulnMatch := finalGovulncheckVersionRE.FindStringSubmatch(securityRuns)
	if vulnMatch == nil {
		t.Fatal("ci.yml security job has no pinned govulncheck invocation")
	}

	bridgeSteps := jobSteps(t, workflowJob(t, wf, "bridge-typecheck"), "bridge-typecheck")
	nodeSetup := findStepByUsesPrefix(t, bridgeSteps, "actions/setup-node@", "bridge-typecheck")
	nodeWith := asMap(t, nodeSetup["with"], "bridge-typecheck.setup-node.with")

	runeSteps := jobSteps(t, workflowJob(t, wf, "desktop-rune"), "desktop-rune")
	rustSetup := findStepByUsesPrefix(t, runeSteps, "dtolnay/rust-toolchain@", "desktop-rune")
	rustWith := asMap(t, rustSetup["with"], "desktop-rune.rust-toolchain.with")

	return finalToolPins{
		lintGoVersion:      asString(t, lintWith["go-version"], "lint.go-version"),
		nonLintGoVersion:   asString(t, securityWith["go-version"], "security.go-version"),
		golangciVersion:    asString(t, lintActionWith["version"], "lint.lint.version"),
		gosecVersion:       gosecMatch[1],
		govulncheckVersion: vulnMatch[1],
		nodeVersion:        asString(t, nodeWith["node-version"], "bridge-typecheck.node-version"),
		rustToolchain:      asString(t, rustWith["toolchain"], "desktop-rune.toolchain"),
	}
}

func countFinalStepToolPin(t *testing.T, step map[string]any, stepLabel string, isLintJob bool, tools finalToolPins, counts *finalToolCounts) {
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
			t.Errorf("%s: go-version = %q, want %q", stepLabel, got, want)
		}
	case strings.HasPrefix(uses, "golangci/golangci-lint-action@"):
		counts.lintActions++
		if !isLintJob {
			t.Errorf("%s: golangci-lint action found outside lint job", stepLabel)
		}
		with := asMap(t, step["with"], stepLabel+".with")
		if got := asString(t, with["version"], stepLabel+".version"); got != tools.golangciVersion {
			t.Errorf("%s: golangci-lint version = %q, want %q", stepLabel, got, tools.golangciVersion)
		}
	case strings.HasPrefix(uses, "actions/setup-node@"):
		counts.setupNodes++
		with := asMap(t, step["with"], stepLabel+".with")
		if got := asString(t, with["node-version"], stepLabel+".node-version"); got != tools.nodeVersion {
			t.Errorf("%s: node-version = %q, want %q", stepLabel, got, tools.nodeVersion)
		}
	case strings.HasPrefix(uses, "dtolnay/rust-toolchain@"):
		counts.rustSetups++
		with := asMap(t, step["with"], stepLabel+".with")
		if got := asString(t, with["toolchain"], stepLabel+".toolchain"); got != tools.rustToolchain {
			t.Errorf("%s: rust toolchain = %q, want %q", stepLabel, got, tools.rustToolchain)
		}
	}
}

func assertFinalJobRunPins(t *testing.T, label, id, runs string, tools finalToolPins) {
	t.Helper()
	if id != "security" {
		return
	}
	if !strings.Contains(runs, "go install github.com/securego/gosec/v2/cmd/gosec@"+tools.gosecVersion) {
		t.Errorf("%s.%s: gosec install is not pinned to %s", label, id, tools.gosecVersion)
	}
	if match := finalGosecVersionRE.FindStringSubmatch(runs); match == nil || match[1] != tools.gosecVersion {
		t.Errorf("%s.%s: gosec install version = %v, want %s", label, id, match, tools.gosecVersion)
	}
	if !strings.Contains(runs, "go run golang.org/x/vuln/cmd/govulncheck@"+tools.govulncheckVersion+" ./...") {
		t.Errorf("%s.%s: govulncheck is not pinned to %s", label, id, tools.govulncheckVersion)
	}
}

func joinedStepRuns(steps []map[string]any) string {
	var runs []string
	for _, step := range steps {
		if run := stepRun(step); run != "" {
			runs = append(runs, run)
		}
	}
	return strings.Join(runs, "\n")
}
