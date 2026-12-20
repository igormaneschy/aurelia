package ciworkflow

import "testing"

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
}
