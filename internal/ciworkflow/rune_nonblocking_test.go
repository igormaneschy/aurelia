package ciworkflow

import (
	"strings"
	"testing"
)

// desktop-rune is visible and conditional, but it is not a blocking profile
// job and must stay outside ci-required's needs.
func assertRuneNonBlockingAggregator(t *testing.T, wf map[string]any, needs []string) {
	t.Helper()
	if containsString(needs, "desktop-rune") {
		t.Error("ci-required needs must exclude non-blocking desktop-rune")
	}
	if containsString(needs, "next-desktop-rune") {
		t.Error("ci-required needs must not reference staging next-desktop-rune")
	}
	runeJob := workflowJob(t, wf, "desktop-rune")
	if name := asString(t, runeJob["name"], "desktop-rune.name"); name != "desktop-rune" {
		t.Errorf("desktop-rune visible name = %q, want desktop-rune", name)
	}
	assertSelectionCondition(t, runeJob, "desktop-rune", "desktop-rune")
	assertRuneDistributionGate(t, runeJob)
}

// assertRuneDistributionGate pins the per-event contract for the only macOS
// job in ci.yml with its COMPLETE normalized condition: desktop-rune runs
// only for distribution events -- workflow_dispatch and pushes to
// refs/tags/v* -- mirroring the gate the TUI artifact uploads use, and only
// when the selector also picked desktop-rune. The release trigger was
// retired (a published release re-ran distribution next to the tag push),
// so no clause may reference it. Local development events (pull requests,
// branch pushes) must never allocate the macOS runner.
// Exact equality is deliberate: substring checks would still pass when an
// extra OR/AND clause (e.g. another event name) is appended, which would
// silently re-open macOS allocation for development.
func assertRuneDistributionGate(t *testing.T, job map[string]any) {
	t.Helper()
	raw, ok := job["if"]
	if !ok {
		t.Fatalf("desktop-rune: missing if condition")
	}
	// Whitespace-normalized so YAML line folding cannot mask a contract break.
	condition := strings.Join(strings.Fields(asString(t, raw, "desktop-rune.if")), " ")
	want := "${{ needs.changes.result == 'success' && fromJSON(needs.changes.outputs.scope).selection['desktop-rune'] == true && (github.event_name == 'workflow_dispatch' || (github.event_name == 'push' && startsWith(github.ref, 'refs/tags/v'))) }}"
	if condition != want {
		t.Errorf("desktop-rune: normalized if condition does not match the distribution-gate contract\n got: %s\nwant: %s", condition, want)
	}
}
