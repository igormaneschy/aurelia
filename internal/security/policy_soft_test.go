package security

import "testing"

func TestDefaultConfigRecordsSoftRulesUntilEnabled(t *testing.T) {
	if DefaultConfig().SoftRulesEnforced {
		t.Fatal("soft rules must default to record-only (stage 1)")
	}
}
