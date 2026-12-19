package ciworkflow

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

type legacyExpectedStep struct {
	name       string
	usesPrefix string
	run        string
}

var legacyExpectedTUITargets = [][2]string{
	{"linux", "amd64"},
	{"linux", "arm64"},
	{"darwin", "amd64"},
	{"darwin", "arm64"},
}

func scriptLines(lines ...string) string {
	return strings.Join(lines, "\n")
}

var legacyExpectedSteps = map[string]map[string][]legacyExpectedStep{
	"ci.yml": {
		"lint": {
			{name: "Checkout", usesPrefix: "actions/checkout@"},
			{name: "Setup Go", usesPrefix: "actions/setup-go@"},
			{name: "Lint", usesPrefix: "golangci/golangci-lint-action@"},
		},
		"security": {
			{name: "Checkout", usesPrefix: "actions/checkout@"},
			{name: "Setup Go", usesPrefix: "actions/setup-go@"},
			{name: "Cache Go", usesPrefix: "actions/cache@"},
			{name: "Install gosec", run: "go install github.com/securego/gosec/v2/cmd/gosec@v2.30.0"},
			{name: "Run gosec", run: gosecRules},
			{name: "Run govulncheck", run: "go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./..."},
		},
		"bridge-typecheck": {
			{name: "Checkout", usesPrefix: "actions/checkout@"},
			{name: "Setup Node", usesPrefix: "actions/setup-node@"},
			{name: "Install bridge dependencies", run: "npm ci"},
			{name: "Typecheck bridge", run: "npm run typecheck"},
			{name: "Build bridge", run: "npm run build"},
			{name: "Test bridge policy", run: "npm test"},
			{name: "Verify bridge bundle is in sync", run: scriptLines(
				"if ! git diff --stat --exit-code bridge/bundle.js internal/bridge/bundle.js; then",
				`  echo "ERROR: bridge bundle is out of sync. Run 'cd bridge && npm run build && cp bundle.js ../internal/bridge/bundle.js' and commit the changes."`,
				"  exit 1",
				"fi",
			)},
		},
		"test-build": {
			{name: "Checkout", usesPrefix: "actions/checkout@"},
			{name: "Setup Go", usesPrefix: "actions/setup-go@"},
			{name: "Cache Go", usesPrefix: "actions/cache@"},
			{name: "Configure git", run: scriptLines(
				`git config --global user.email "ci@aurelia.test"`,
				`git config --global user.name "Aurelia CI"`,
			)},
			{name: "Test", run: "go test -coverprofile=coverage.out ./..."},
			{name: "Race test async hot paths", run: "go test -race ./internal/pipeline ./internal/telegram"},
			{name: "Coverage", run: "go tool cover -func=coverage.out | tail -1"},
			{name: "Verify Go build compiles cleanly", run: `go build -trimpath -ldflags "-s -w" -o ./build/aurelia ./cmd/aurelia`},
		},
		"tui-build": {
			{name: "Checkout", usesPrefix: "actions/checkout@"},
			{name: "Setup Go", usesPrefix: "actions/setup-go@"},
			{name: "Build aurelia-tui (${{ matrix.goos }}/${{ matrix.goarch }})", run: scriptLines(
				"mkdir -p dist",
				`go build -trimpath -ldflags "-s -w" \`,
				"  -o dist/aurelia-tui-${{ matrix.goos }}-${{ matrix.goarch }} \\",
				"  ./cmd/aurelia-tui",
			)},
			{name: "Upload TUI artifact", usesPrefix: "actions/upload-artifact@"},
		},
		"desktop-rune": {
			{name: "Checkout", usesPrefix: "actions/checkout@"},
			{name: "Install Rust toolchain", usesPrefix: "dtolnay/rust-toolchain@"},
			{name: "Cache Cargo", usesPrefix: "actions/cache@"},
			{name: "Test Rune client", run: "cargo test --locked --manifest-path desktop-rune/Cargo.toml"},
			{name: "Test IPC client", run: "cargo test --manifest-path desktop-rune/crates/aurelia-ipc/Cargo.toml"},
		},
	},
	"golangci-lint.yml": {
		"golangci": {
			{name: "Checkout", usesPrefix: "actions/checkout@"},
			{name: "Setup Go", usesPrefix: "actions/setup-go@"},
			{name: "Run golangci-lint", usesPrefix: "golangci/golangci-lint-action@"},
		},
	},
	"govulncheck.yml": {
		"govulncheck": {
			{name: "Checkout", usesPrefix: "actions/checkout@"},
			{name: "Setup Go", usesPrefix: "actions/setup-go@"},
			{name: "Install govulncheck", run: "go install golang.org/x/vuln/cmd/govulncheck@v1.11.0"},
			{name: "Run govulncheck", run: "govulncheck ./..."},
		},
	},
}

func TestLegacyRequiredChecksAndCoveragePreserved(t *testing.T) {
	contexts := legacyRequiredContexts(t)
	wantContexts := []string{
		"bridge-typecheck",
		"golangci",
		"govulncheck",
		"lint",
		"scan",
		"security",
		"test-build",
		"tui-build (darwin, amd64)",
		"tui-build (darwin, arm64)",
		"tui-build (linux, amd64)",
		"tui-build (linux, arm64)",
	}
	sort.Strings(wantContexts)
	var gotContexts []string
	for name, count := range contexts {
		if count != 1 {
			t.Errorf("required legacy context %q count = %d, want 1", name, count)
		}
		gotContexts = append(gotContexts, name)
	}
	sort.Strings(gotContexts)
	if strings.Join(gotContexts, "|") != strings.Join(wantContexts, "|") {
		t.Errorf("legacy required contexts = %v, want %v", gotContexts, wantContexts)
	}

	for _, file := range legacyWorkflowFiles {
		wf, _ := loadWorkflow(t, file)
		for _, id := range legacyExpectedJobs[file] {
			assertLegacyExactSteps(t, wf, file, id)
		}
	}

	ciWF, _ := loadWorkflow(t, "ci.yml")
	assertLegacyLintContract(t, ciWF, "ci.yml", "lint", "version", "args")
	assertLegacyTUIJob(t, ciWF, "tui-build")

	lintWF, _ := loadWorkflow(t, "golangci-lint.yml")
	assertLegacyLintContract(t, lintWF, "golangci-lint.yml", "golangci", "version")
}

func TestLegacyUnexpectedStepsCommandsAndLintKeysRejected(t *testing.T) {
	wf, _ := loadWorkflow(t, "govulncheck.yml")
	job := workflowJob(t, wf, "govulncheck")
	steps := jobSteps(t, job, "govulncheck.yml.govulncheck")
	expected := legacyExpectedSteps["govulncheck.yml"]["govulncheck"]
	if problems := legacyStepProblems(steps, expected); len(problems) != 0 {
		t.Fatalf("baseline govulncheck step contract failed: %v", problems)
	}

	extraSteps := append(append([]map[string]any(nil), steps...), map[string]any{"name": "Extra", "run": "echo extra"})
	if problems := legacyStepProblems(extraSteps, expected); len(problems) == 0 {
		t.Error("additional step was not rejected")
	}

	modifiedSteps := append([]map[string]any(nil), steps...)
	last := copyStepMap(steps[len(steps)-1])
	last["run"] = stepRun(last) + "\necho extra"
	modifiedSteps[len(modifiedSteps)-1] = last
	if problems := legacyStepProblems(modifiedSteps, expected); len(problems) == 0 {
		t.Error("additional command in an existing step was not rejected")
	}

	lintWF, _ := loadWorkflow(t, "golangci-lint.yml")
	lintSteps := jobSteps(t, workflowJob(t, lintWF, "golangci"), "golangci-lint.yml.golangci")
	action := findStepByUsesPrefix(t, lintSteps, "golangci/golangci-lint-action@", "golangci-lint.yml.golangci")
	if problems := exactWithKeysProblems(action, "version"); len(problems) != 0 {
		t.Fatalf("baseline dedicated lint with keys failed: %v", problems)
	}
	for _, key := range []string{"args", "skip-cache"} {
		mutated := copyStepMap(action)
		withRaw := asMap(t, action["with"], "golangci-lint.yml.golangci.with")
		withCopy := make(map[string]any, len(withRaw)+1)
		for k, v := range withRaw {
			withCopy[k] = v
		}
		withCopy[key] = "unexpected"
		mutated["with"] = withCopy
		problems := exactWithKeysProblems(mutated, "version")
		if len(problems) == 0 || !strings.Contains(strings.Join(problems, "; "), "unexpected with key") {
			t.Errorf("dedicated lint additional with key %q not rejected: %v", key, problems)
		}
	}
}

func legacyStepProblems(steps []map[string]any, expected []legacyExpectedStep) []string {
	if len(steps) != len(expected) {
		return []string{fmt.Sprintf("steps count = %d, want %d", len(steps), len(expected))}
	}
	var problems []string
	for i, want := range expected {
		got := steps[i]
		if name := stepName(got); name != want.name {
			problems = append(problems, fmt.Sprintf("step %d name = %q, want %q", i, name, want.name))
		}
		uses := stepUses(got)
		run := strings.TrimSpace(stepRun(got))
		if want.usesPrefix != "" {
			if !strings.HasPrefix(uses, want.usesPrefix) {
				problems = append(problems, fmt.Sprintf("step %d (%s) uses = %q, want prefix %q", i, want.name, uses, want.usesPrefix))
			}
			if run != "" {
				problems = append(problems, fmt.Sprintf("step %d (%s) unexpectedly defines run", i, want.name))
			}
			continue
		}
		if uses != "" {
			problems = append(problems, fmt.Sprintf("step %d (%s) unexpectedly defines uses %q", i, want.name, uses))
		}
		if run != want.run {
			problems = append(problems, fmt.Sprintf("step %d (%s) run = %q, want %q", i, want.name, run, want.run))
		}
	}
	return problems
}

func exactWithKeysProblems(step map[string]any, allowed ...string) []string {
	raw, ok := step["with"]
	if !ok {
		return []string{"missing with block"}
	}
	with, ok := optionalMap(raw)
	if !ok {
		return []string{fmt.Sprintf("with block has unsupported type %T", raw)}
	}
	allowedSet := make(map[string]bool, len(allowed))
	for _, key := range allowed {
		allowedSet[key] = true
	}
	var problems []string
	keys := make([]string, 0, len(with))
	for key := range with {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if !allowedSet[key] {
			problems = append(problems, fmt.Sprintf("unexpected with key %q", key))
		}
	}
	for _, key := range allowed {
		if _, ok := with[key]; !ok {
			problems = append(problems, fmt.Sprintf("missing with key %q", key))
		}
	}
	return problems
}

func assertLegacyExactSteps(t *testing.T, wf map[string]any, file, id string) {
	t.Helper()
	expected, ok := legacyExpectedSteps[file][id]
	if !ok {
		t.Fatalf("missing expected step contract for %s:%s", file, id)
	}
	steps := jobSteps(t, workflowJob(t, wf, id), file+"."+id)
	for _, problem := range legacyStepProblems(steps, expected) {
		t.Errorf("%s.%s: %s", file, id, problem)
	}
}

func assertLegacyLintContract(t *testing.T, wf map[string]any, file, id string, actionKeys ...string) {
	t.Helper()
	steps := jobSteps(t, workflowJob(t, wf, id), file+"."+id)
	setup := findStepByUsesPrefix(t, steps, "actions/setup-go@", file+"."+id)
	for _, problem := range exactWithKeysProblems(setup, "go-version") {
		t.Errorf("%s.%s setup-go: %s", file, id, problem)
	}
	action := findStepByUsesPrefix(t, steps, "golangci/golangci-lint-action@", file+"."+id)
	for _, problem := range exactWithKeysProblems(action, actionKeys...) {
		t.Errorf("%s.%s lint: %s", file, id, problem)
	}
	with := asMap(t, action["with"], file+"."+id+".lint.with")
	if got := asString(t, with["version"], file+"."+id+".version"); got != "v2.13.2" {
		t.Errorf("%s.%s lint version = %q, want v2.13.2", file, id, got)
	}
	if containsString(actionKeys, "args") {
		if got := asString(t, with["args"], file+"."+id+".args"); got != "--timeout=5m ./..." {
			t.Errorf("%s.%s lint args = %q, want --timeout=5m ./...", file, id, got)
		}
	}
}

func copyStepMap(step map[string]any) map[string]any {
	out := make(map[string]any, len(step))
	for key, value := range step {
		out[key] = value
	}
	return out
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

func legacyRequiredContexts(t *testing.T) map[string]int {
	t.Helper()
	counts := map[string]int{}
	visibleName := func(label, id string, job map[string]any) string {
		if rawName, ok := job["name"]; ok {
			return asString(t, rawName, label+".jobs."+id+".name")
		}
		return id
	}
	for _, file := range []string{"ci.yml", "golangci-lint.yml", "govulncheck.yml", "gitleaks.yml"} {
		wf, _ := loadWorkflow(t, file)
		for id, rawJob := range workflowJobs(t, wf) {
			job := asMap(t, rawJob, file+".jobs."+id)
			if file == "ci.yml" && id == "desktop-rune" {
				continue
			}
			if file == "ci.yml" && id == "tui-build" {
				for _, pair := range legacyTUITargets(t, job, file) {
					counts[fmt.Sprintf("%s (%s, %s)", visibleName(file, id, job), pair[0], pair[1])]++
				}
				continue
			}
			counts[visibleName(file, id, job)]++
		}
	}
	return counts
}

func legacyTUITargets(t *testing.T, job map[string]any, label string) [][2]string {
	t.Helper()
	strategy := asMap(t, job["strategy"], label+".strategy")
	matrix := asMap(t, strategy["matrix"], label+".strategy.matrix")
	rawInclude, ok := matrix["include"]
	if !ok {
		t.Fatalf("%s: tui-build matrix missing include list", label)
	}
	items := asList(t, rawInclude, label+".strategy.matrix.include")
	pairs := make([][2]string, 0, len(items))
	for i, rawItem := range items {
		item := asMap(t, rawItem, fmt.Sprintf("%s.include[%d]", label, i))
		pairs = append(pairs, [2]string{
			asString(t, item["goos"], fmt.Sprintf("%s.include[%d].goos", label, i)),
			asString(t, item["goarch"], fmt.Sprintf("%s.include[%d].goarch", label, i)),
		})
	}
	return pairs
}

func assertLegacyTUIJob(t *testing.T, wf map[string]any, id string) {
	t.Helper()
	job := workflowJob(t, wf, id)
	pairs := legacyTUITargets(t, job, "ci.yml."+id)
	want := map[string]bool{}
	for _, target := range legacyExpectedTUITargets {
		want[target[0]+"/"+target[1]] = true
	}
	got := map[string]bool{}
	for _, pair := range pairs {
		got[pair[0]+"/"+pair[1]] = true
	}
	if len(pairs) != len(legacyExpectedTUITargets) || len(got) != len(want) {
		t.Errorf("ci.yml tui-build matrix targets = %v, want %v", pairs, legacyExpectedTUITargets)
	}
	for pair := range want {
		if !got[pair] {
			t.Errorf("ci.yml tui-build missing matrix target %s", pair)
		}
	}

	steps := jobSteps(t, job, "ci.yml."+id)
	buildStep := findStepByRunContains(t, steps, "./cmd/aurelia-tui", "ci.yml."+id)
	env := asMap(t, buildStep["env"], "ci.yml."+id+".build.env")
	if got := asString(t, env["GOOS"], "ci.yml."+id+".build.env.GOOS"); got != "${{ matrix.goos }}" {
		t.Errorf("ci.yml tui-build GOOS = %q, want ${{ matrix.goos }}", got)
	}
	if got := asString(t, env["GOARCH"], "ci.yml."+id+".build.env.GOARCH"); got != "${{ matrix.goarch }}" {
		t.Errorf("ci.yml tui-build GOARCH = %q, want ${{ matrix.goarch }}", got)
	}
	upload := findStepByUsesPrefix(t, steps, "actions/upload-artifact@", "ci.yml."+id)
	for _, problem := range exactWithKeysProblems(upload, "name", "path", "if-no-files-found") {
		t.Errorf("ci.yml tui-build upload: %s", problem)
	}
	uploadWith := asMap(t, upload["with"], "ci.yml."+id+".upload.with")
	for key, wantValue := range map[string]string{
		"name":              "aurelia-tui-${{ matrix.goos }}-${{ matrix.goarch }}",
		"path":              "dist/aurelia-tui-${{ matrix.goos }}-${{ matrix.goarch }}",
		"if-no-files-found": "error",
	} {
		if got := asString(t, uploadWith[key], "ci.yml."+id+".upload."+key); got != wantValue {
			t.Errorf("ci.yml tui-build upload %s = %q, want %q", key, got, wantValue)
		}
	}
}

func findStepByRunContains(t *testing.T, steps []map[string]any, substr, label string) map[string]any {
	t.Helper()
	for _, step := range steps {
		if strings.Contains(stepRun(step), substr) {
			return step
		}
	}
	t.Fatalf("%s: no step run contains %q", label, substr)
	return nil
}
