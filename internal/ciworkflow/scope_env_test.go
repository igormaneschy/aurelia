package ciworkflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runnerEnvFor(event, ref, eventPath string) []string {
	env := []string{
		"GITHUB_EVENT_NAME=" + event,
		"GITHUB_REF=" + ref,
		"GITHUB_SHA=0123456789abcdef0123456789abcdef01234567",
		"PR_BASE_SHA=1111111111111111111111111111111111111111",
		"PR_HEAD_SHA=2222222222222222222222222222222222222222",
		"PUSH_BEFORE_SHA=3333333333333333333333333333333333333333",
		"PUSH_AFTER_SHA=4444444444444444444444444444444444444444",
		"NEEDS_JSON={}",
		"SELECTION_JSON={}",
	}
	if eventPath != "" {
		env = append(env, "GITHUB_EVENT_PATH="+eventPath)
	}
	return env
}

func TestSanitizedCommandEnv(t *testing.T) {
	for _, key := range []string{
		"GITHUB_EVENT_NAME", "GITHUB_REF", "GITHUB_EVENT_PATH", "GITHUB_SHA",
		"PR_BASE_SHA", "PR_HEAD_SHA", "PUSH_BEFORE_SHA", "PUSH_AFTER_SHA",
		"NEEDS_JSON", "SELECTION_JSON",
	} {
		t.Setenv(key, "ambient")
	}
	env := sanitizedCommandEnv([]string{
		"GITHUB_EVENT_NAME=push",
		"GITHUB_REF=refs/tags/v1.2.3",
		"NEEDS_JSON=override-needs",
		"SELECTION_JSON=override-selection",
	})
	values := make(map[string]string)
	for _, item := range env {
		parts := strings.SplitN(item, "=", 2)
		if len(parts) == 2 {
			values[parts[0]] = parts[1]
		}
	}
	for _, key := range []string{"GITHUB_EVENT_PATH", "GITHUB_SHA", "PR_BASE_SHA", "PR_HEAD_SHA", "PUSH_BEFORE_SHA", "PUSH_AFTER_SHA"} {
		if _, ok := values[key]; ok {
			t.Errorf("ambient runner variable %s leaked into subprocess env", key)
		}
	}
	if values["GITHUB_EVENT_NAME"] != "push" || values["GITHUB_REF"] != "refs/tags/v1.2.3" {
		t.Errorf("intentional GITHUB overrides not preserved: %v", values)
	}
	if values["NEEDS_JSON"] != "override-needs" || values["SELECTION_JSON"] != "override-selection" {
		t.Errorf("intentional NEEDS/SELECTION overrides not preserved: %v", values)
	}
	if _, ok := values["PATH"]; !ok {
		t.Error("PATH must be preserved for subprocesses")
	}
}

func assertScopeFixtureHermetic(t *testing.T, docsFixture []byte, runnerEnv []string, eventPath string) {
	t.Helper()
	fileRes, _ := runScopeFixtureWithEnv(t, docsFixture, runnerEnv)
	assertSelection(t, fileRes, wantJobs())
	stdinRes, _ := runScopeStdinFixtureWithEnv(t, docsFixture, runnerEnv)
	assertSelection(t, stdinRes, wantJobs())

	t.Setenv("GITHUB_EVENT_NAME", "release")
	t.Setenv("GITHUB_REF", "refs/tags/v9.9.9")
	t.Setenv("GITHUB_EVENT_PATH", eventPath)
	t.Setenv("GITHUB_SHA", "0123456789abcdef0123456789abcdef01234567")
	t.Setenv("PR_BASE_SHA", "1111111111111111111111111111111111111111")
	t.Setenv("PR_HEAD_SHA", "2222222222222222222222222222222222222222")
	t.Setenv("PUSH_BEFORE_SHA", "3333333333333333333333333333333333333333")
	t.Setenv("PUSH_AFTER_SHA", "4444444444444444444444444444444444444444")
	t.Setenv("NEEDS_JSON", "{}")
	t.Setenv("SELECTION_JSON", "{}")
	ambientRes, _ := runScopeFixture(t, docsFixture)
	assertSelection(t, ambientRes, wantJobs())
	ambientStdinRes, _ := runScopeStdinFixture(t, docsFixture)
	assertSelection(t, ambientStdinRes, wantJobs())
}

func assertScopeProductionAndFlagsFull(t *testing.T, docsFixture []byte, runnerEnv, explicit []string) {
	t.Helper()
	prodOut, prodErr, prodCode := runPythonScript(t, "", "ci_scope.py", runnerEnv)
	if prodCode != 0 {
		t.Fatalf("production mode failed: exit=%d stderr=%s stdout=%s", prodCode, prodErr, prodOut)
	}
	prodRes, _ := parseScopeResult(t, prodOut)
	assertFull(t, prodRes)

	flagged, _ := runScopeFixtureWithEnv(t, docsFixture, runnerEnv, explicit...)
	assertFull(t, flagged)
	flaggedStdin, _ := runScopeStdinFixtureWithEnv(t, docsFixture, runnerEnv, explicit...)
	assertFull(t, flaggedStdin)
}

func TestScopeFixtureHermeticAndExplicitFull(t *testing.T) {
	docsFixture := []byte("M\tdocs/OPERATIONS.md\n")
	events := []struct {
		name     string
		event    string
		ref      string
		explicit []string
	}{
		{"release", "release", "", []string{"--event", "release"}},
		{"workflow_dispatch", "workflow_dispatch", "", []string{"--event", "workflow_dispatch"}},
		{"tag_push", "push", "refs/tags/v1.2.3", []string{"--event", "push", "--ref", "refs/tags/v1.2.3"}},
	}
	for _, tc := range events {
		t.Run(tc.name, func(t *testing.T) {
			eventPath := filepath.Join(t.TempDir(), "event.json")
			if err := os.WriteFile(eventPath, []byte("{\"ref\":\"refs/tags/v9.9.9\"}"), 0o600); err != nil {
				t.Fatalf("write event payload: %v", err)
			}
			runnerEnv := runnerEnvFor(tc.event, tc.ref, eventPath)
			assertScopeFixtureHermetic(t, docsFixture, runnerEnv, eventPath)
			assertScopeProductionAndFlagsFull(t, docsFixture, runnerEnv, tc.explicit)
		})
	}
}
