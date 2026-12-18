package ciworkflow

import (
	"encoding/json"
	"strings"
	"testing"
)

var nextProfileJobs = []string{
	"next-changes",
	"next-lint",
	"next-security",
	"next-test-build",
	"next-bridge-typecheck",
	"next-tui-linux-amd64",
	"next-tui-linux-arm64",
	"next-tui-darwin-amd64",
	"next-tui-darwin-arm64",
}

var finalProfileJobs = []string{
	"changes",
	"lint",
	"security",
	"test-build",
	"bridge-typecheck",
	"tui-linux-amd64",
	"tui-linux-arm64",
	"tui-darwin-amd64",
	"tui-darwin-arm64",
}

func selectionJSON(t *testing.T, mode string, selection map[string]bool) string {
	t.Helper()
	payload := map[string]any{
		"version":   1,
		"mode":      mode,
		"selection": selection,
		"reasons":   []string{"test"},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal selection: %v", err)
	}
	return string(raw)
}

func selectionJSONWith(t *testing.T, mutate func(map[string]any)) string {
	t.Helper()
	payload := map[string]any{
		"version":   1,
		"mode":      "full",
		"selection": wantJobs(allScopeJobs...),
		"reasons":   []string{"test"},
	}
	mutate(payload)
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal selection: %v", err)
	}
	return string(raw)
}

func allSuccessResults(jobs []string) map[string]string {
	results := make(map[string]string, len(jobs))
	for _, job := range jobs {
		results[job] = "success"
	}
	return results
}

func needsJSON(t *testing.T, _ []string, results map[string]string) string {
	t.Helper()
	needs := make(map[string]any, len(results))
	for job, result := range results {
		needs[job] = map[string]any{"result": result, "outputs": map[string]any{}}
	}
	raw, err := json.Marshal(needs)
	if err != nil {
		t.Fatalf("marshal needs: %v", err)
	}
	return string(raw)
}

func docsOnlyResults(jobs []string) map[string]string {
	results := make(map[string]string, len(jobs))
	for i, job := range jobs {
		if i == 0 {
			results[job] = "success"
		} else {
			results[job] = "skipped"
		}
	}
	return results
}

func runRequired(t *testing.T, profile, selection, needs string) (int, string, string) {
	t.Helper()
	env := []string{"SELECTION_JSON=" + selection, "NEEDS_JSON=" + needs}
	out, errOut, code := runPythonScript(t, "", "ci_required.py", env, "--profile", profile)
	return code, out, errOut
}

func assertRequiredPass(t *testing.T, code int, stdout, stderr string) {
	t.Helper()
	if code != 0 {
		t.Fatalf("expected ci_required.py pass, got exit=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "PASS") {
		t.Fatalf("expected PASS diagnostic on stdout, got %q", stdout)
	}
}

func assertRequiredFail(t *testing.T, code int, stdout, stderr, contains string) {
	t.Helper()
	if code == 0 {
		t.Fatalf("ci_required.py unexpectedly passed: stdout=%s stderr=%s", stdout, stderr)
	}
	if !strings.Contains(stderr, "FAIL") {
		t.Fatalf("expected FAIL diagnostic on stderr, got %q", stderr)
	}
	if contains != "" && !strings.Contains(stderr, contains) {
		t.Fatalf("expected diagnostic to contain %q, got %q", contains, stderr)
	}
}

func TestRequiredNextAndFinalSuccess(t *testing.T) {
	profiles := []struct {
		name string
		jobs []string
	}{
		{"next", nextProfileJobs},
		{"final", finalProfileJobs},
	}
	for _, profile := range profiles {
		t.Run(profile.name, func(t *testing.T) {
			selection := selectionJSON(t, "full", wantJobs(allScopeJobs...))
			needs := needsJSON(t, profile.jobs, allSuccessResults(profile.jobs))
			code, stdout, stderr := runRequired(t, profile.name, selection, needs)
			assertRequiredPass(t, code, stdout, stderr)
		})
	}
}

func TestRequiredDocsOnlySkipsAndOverExecution(t *testing.T) {
	selection := selectionJSON(t, "selected", wantJobs())
	needs := needsJSON(t, nextProfileJobs, docsOnlyResults(nextProfileJobs))
	code, stdout, stderr := runRequired(t, "next", selection, needs)
	assertRequiredPass(t, code, stdout, stderr)

	overExecuted := docsOnlyResults(nextProfileJobs)
	overExecuted["next-lint"] = "success"
	code, stdout, stderr = runRequired(t, "next", selection, needsJSON(t, nextProfileJobs, overExecuted))
	assertRequiredPass(t, code, stdout, stderr)

	tuiOverExecuted := docsOnlyResults(nextProfileJobs)
	tuiOverExecuted["next-tui-linux-amd64"] = "success"
	code, stdout, stderr = runRequired(t, "next", selection, needsJSON(t, nextProfileJobs, tuiOverExecuted))
	assertRequiredFail(t, code, stdout, stderr, "next-tui-linux-amd64")
}

func TestRequiredMalformedSelectionAndSelectorFailure(t *testing.T) {
	fullSelection := selectionJSON(t, "full", wantJobs(allScopeJobs...))
	needs := needsJSON(t, nextProfileJobs, allSuccessResults(nextProfileJobs))

	duplicateSelection := strings.Replace(fullSelection, `"lint":true`, `"lint":true,"lint":true`, 1)
	if duplicateSelection == fullSelection {
		t.Fatal("failed to construct duplicate selection fixture")
	}

	cases := []struct {
		name      string
		selection string
		contains  string
	}{
		{"missing", "", "missing selection JSON"},
		{"empty", " ", "missing selection JSON"},
		{"invalid-json", "{not json", "selection"},
		{"bad-version", `{"version":2,"mode":"full","selection":{"lint":true,"security":true,"test-build":true,"bridge-typecheck":true,"desktop-rune":true,"tui":true}}`, "version"},
		{"bad-mode", selectionJSONWith(t, func(p map[string]any) { p["mode"] = "sometimes" }), "mode"},
		{"missing-key", `{"version":1,"mode":"selected","selection":{"lint":true}}`, "selection"},
		{"extra-top-key", selectionJSONWith(t, func(p map[string]any) { p["tui_targets"] = []string{"next-tui-linux-amd64"} }), "unexpected keys"},
		{"extra-selection-key", selectionJSONWith(t, func(p map[string]any) {
			p["selection"].(map[string]bool)["tui-targets"] = true
		}), "selection"},
		{"non-bool", selectionJSONWith(t, func(p map[string]any) {
			p["selection"].(map[string]bool)["lint"] = true
			p["mode"] = "selected"
			p["selection"] = map[string]any{"lint": "true", "security": true, "test-build": true, "bridge-typecheck": true, "desktop-rune": true, "tui": true}
		}), "boolean"},
		{"full-with-skip", selectionJSONWith(t, func(p map[string]any) {
			p["selection"] = wantJobs(allScopeJobs[:len(allScopeJobs)-1]...)
		}), "mode full"},
		{"duplicate-key", duplicateSelection, "duplicate JSON key"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := runRequired(t, "next", tc.selection, needs)
			assertRequiredFail(t, code, stdout, stderr, tc.contains)
		})
	}

	selectorFailed := allSuccessResults(nextProfileJobs)
	selectorFailed["next-changes"] = "failure"
	code, stdout, stderr := runRequired(t, "next", fullSelection, needsJSON(t, nextProfileJobs, selectorFailed))
	assertRequiredFail(t, code, stdout, stderr, "next-changes")

	selectorSkipped := allSuccessResults(nextProfileJobs)
	selectorSkipped["next-changes"] = "skipped"
	code, stdout, stderr = runRequired(t, "next", fullSelection, needsJSON(t, nextProfileJobs, selectorSkipped))
	assertRequiredFail(t, code, stdout, stderr, "next-changes")
}

func TestRequiredExpectedFailureSkipCancel(t *testing.T) {
	selection := selectionJSON(t, "full", wantJobs(allScopeJobs...))
	selectedJobs := []string{"next-lint", "next-security", "next-test-build", "next-bridge-typecheck"}
	for _, job := range selectedJobs {
		for _, result := range []string{"skipped", "failure", "cancelled"} {
			t.Run(job+"_"+result, func(t *testing.T) {
				results := allSuccessResults(nextProfileJobs)
				results[job] = result
				code, stdout, stderr := runRequired(t, "next", selection, needsJSON(t, nextProfileJobs, results))
				assertRequiredFail(t, code, stdout, stderr, job)
			})
		}
	}
}

func TestRequiredUnexpectedFailureAndCancel(t *testing.T) {
	selection := selectionJSON(t, "selected", wantJobs())
	for _, result := range []string{"failure", "cancelled"} {
		t.Run(result, func(t *testing.T) {
			results := docsOnlyResults(nextProfileJobs)
			results["next-bridge-typecheck"] = result
			code, stdout, stderr := runRequired(t, "next", selection, needsJSON(t, nextProfileJobs, results))
			assertRequiredFail(t, code, stdout, stderr, "next-bridge-typecheck")
		})
	}
}

func TestRequiredNeedsMalformedMissingAndUnknown(t *testing.T) {
	selection := selectionJSON(t, "full", wantJobs(allScopeJobs...))
	baseNeeds := needsJSON(t, nextProfileJobs, allSuccessResults(nextProfileJobs))

	duplicateNeeds := strings.Replace(
		baseNeeds,
		`"next-tui-linux-amd64":{"outputs":{},"result":"success"}`,
		`"next-tui-linux-amd64":{"outputs":{},"result":"success"},"next-tui-linux-amd64":{"outputs":{},"result":"success"}`,
		1,
	)
	if duplicateNeeds == baseNeeds {
		t.Fatal("failed to construct duplicate needs fixture")
	}

	missingResult := strings.Replace(baseNeeds, `"next-lint":{"outputs":{},"result":"success"}`, `"next-lint":{"outputs":{}}`, 1)
	if missingResult == baseNeeds {
		t.Fatal("failed to construct missing result fixture")
	}
	unknownStatus := strings.Replace(baseNeeds, `"next-lint":{"outputs":{},"result":"success"}`, `"next-lint":{"outputs":{},"result":"timed_out"}`, 1)
	if unknownStatus == baseNeeds {
		t.Fatal("failed to construct unknown status fixture")
	}
	unknownField := strings.Replace(baseNeeds, `"next-lint":{"outputs":{},"result":"success"}`, `"next-lint":{"outputs":{},"result":"success","extra":true}`, 1)
	if unknownField == baseNeeds {
		t.Fatal("failed to construct unknown field fixture")
	}

	missingJob := allSuccessResults(nextProfileJobs)
	delete(missingJob, "next-tui-darwin-arm64")
	unknownJobNeeds := allSuccessResults(nextProfileJobs)
	unknownJobNeeds["next-tui"] = "success"

	cases := []struct {
		name     string
		needs    string
		contains string
	}{
		{"missing-json", "", "missing needs JSON"},
		{"invalid-json", "{bad", "needs"},
		{"not-object", "[]", "needs JSON must be an object"},
		{"missing-tui-job", needsJSON(t, nextProfileJobs, missingJob), "next-tui-darwin-arm64"},
		{"unknown-job", needsJSON(t, nextProfileJobs, unknownJobNeeds), "unexpected jobs"},
		{"duplicate-tui-key", duplicateNeeds, "duplicate JSON key"},
		{"missing-result", missingResult, "missing result"},
		{"unknown-status", unknownStatus, "unknown result"},
		{"unknown-field", unknownField, "unexpected keys"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := runRequired(t, "next", selection, tc.needs)
			assertRequiredFail(t, code, stdout, stderr, tc.contains)
		})
	}
}

func TestRequiredTUIResultsIndividual(t *testing.T) {
	selection := selectionJSON(t, "full", wantJobs(allScopeJobs...))
	tuiJobs := []string{
		"next-tui-linux-amd64",
		"next-tui-linux-arm64",
		"next-tui-darwin-amd64",
		"next-tui-darwin-arm64",
	}
	for _, badResult := range []string{"failure", "skipped", "cancelled"} {
		for _, badJob := range tuiJobs {
			t.Run(badJob+"_"+badResult, func(t *testing.T) {
				results := allSuccessResults(nextProfileJobs)
				results[badJob] = badResult
				code, stdout, stderr := runRequired(t, "next", selection, needsJSON(t, nextProfileJobs, results))
				assertRequiredFail(t, code, stdout, stderr, badJob)
			})
		}
	}

	missingOne := allSuccessResults(nextProfileJobs)
	delete(missingOne, "next-tui-darwin-amd64")
	code, stdout, stderr := runRequired(t, "next", selection, needsJSON(t, nextProfileJobs, missingOne))
	assertRequiredFail(t, code, stdout, stderr, "next-tui-darwin-amd64")

	partialSelection := wantJobs("tui")
	partialNeeds := allSuccessResults(nextProfileJobs)
	for _, job := range []string{"next-lint", "next-security", "next-test-build", "next-bridge-typecheck"} {
		partialNeeds[job] = "skipped"
	}
	code, stdout, stderr = runRequired(t, "next", selectionJSON(t, "selected", partialSelection), needsJSON(t, nextProfileJobs, partialNeeds))
	assertRequiredPass(t, code, stdout, stderr)
}

func TestRequiredProfileMappingMismatch(t *testing.T) {
	selection := selectionJSON(t, "full", wantJobs(allScopeJobs...))
	code, stdout, stderr := runRequired(t, "final", selection, needsJSON(t, nextProfileJobs, allSuccessResults(nextProfileJobs)))
	assertRequiredFail(t, code, stdout, stderr, "needs")
	code, stdout, stderr = runRequired(t, "next", selection, needsJSON(t, finalProfileJobs, allSuccessResults(finalProfileJobs)))
	assertRequiredFail(t, code, stdout, stderr, "needs")
}

func TestRequiredRuneNotRequiredForNextAndFinal(t *testing.T) {
	profiles := []struct {
		name    string
		runeJob string
		jobs    []string
	}{
		{"next", "next-desktop-rune", nextProfileJobs},
		{"final", "desktop-rune", finalProfileJobs},
	}
	for _, profile := range profiles {
		t.Run(profile.name, func(t *testing.T) {
			selection := selectionJSON(t, "full", wantJobs(allScopeJobs...))
			code, stdout, stderr := runRequired(t, profile.name, selection, needsJSON(t, profile.jobs, allSuccessResults(profile.jobs)))
			assertRequiredPass(t, code, stdout, stderr)

			withRune := allSuccessResults(append(append([]string(nil), profile.jobs...), profile.runeJob))
			code, stdout, stderr = runRequired(t, profile.name, selection, needsJSON(t, profile.jobs, withRune))
			assertRequiredFail(t, code, stdout, stderr, "unexpected jobs")
		})
	}
}

func TestRequiredCLIJSONFlags(t *testing.T) {
	selection := selectionJSON(t, "full", wantJobs(allScopeJobs...))
	needs := needsJSON(t, nextProfileJobs, allSuccessResults(nextProfileJobs))
	out, errOut, code := runPythonScript(t, "", "ci_required.py", nil,
		"--profile", "next", "--selection-json", selection, "--needs-json", needs)
	if code != 0 {
		t.Fatalf("ci_required.py flags failed: exit=%d stdout=%s stderr=%s", code, out, errOut)
	}
}
