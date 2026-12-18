package ciworkflow

import "testing"

// next-desktop-rune is visible and conditional, but like legacy desktop-rune it
// is not a blocking profile job and must stay outside ci-required's needs.
func assertRuneNonBlockingAggregator(t *testing.T, wf map[string]any, needs []string) {
	t.Helper()
	if containsString(needs, "next-desktop-rune") {
		t.Error("ci-required needs must exclude non-blocking next-desktop-rune")
	}
	runeJob := workflowJob(t, wf, "next-desktop-rune")
	if name := asString(t, runeJob["name"], "next-desktop-rune.name"); name != "next-desktop-rune" {
		t.Errorf("next-desktop-rune visible name = %q, want next-desktop-rune", name)
	}
	assertSelectionCondition(t, runeJob, "desktop-rune", "next-desktop-rune")
}
