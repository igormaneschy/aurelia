package ciworkflow

import (
	"strings"
	"testing"
)

// TestReleaseTriggerRetiredFromBothWorkflows is the named regression for the
// retired release trigger. A GitHub release published from a v* tag used to
// re-run ci.yml and gitleaks.yml next to the tag push that created it,
// duplicating the macOS desktop-rune allocation and the four TUI artifact
// uploads for the same commit. Distribution now happens on tag pushes and
// workflow_dispatch only; this test pins, per workflow, that the release
// trigger is gone AND that no condition anywhere still references the
// retired event (a dead clause would mislead future readers and re-open the
// duplication if the trigger ever returns). The exact trigger surface
// (pull_request, push with main/v* filters, workflow_dispatch) is pinned by
// assertSupportedTriggers via the per-workflow contract tests.
func TestReleaseTriggerRetiredFromBothWorkflows(t *testing.T) {
	for _, name := range []string{"ci.yml", "gitleaks.yml"} {
		wf, raw := loadWorkflow(t, name)
		triggers := workflowTriggers(t, wf)
		if release, ok := triggers["release"]; ok {
			t.Errorf("%s: release trigger present (%v); distribution must run on tag pushes and workflow_dispatch only", name, release)
		}
		if strings.Contains(raw, "github.event_name == 'release'") {
			t.Errorf("%s: contains a dead \"github.event_name == 'release'\" clause; the retired trigger must not be referenced by any gate", name)
		}
	}
}
