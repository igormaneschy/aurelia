package main

import (
	"testing"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/security"
)

// The soft-rules flag belongs on the bridge that chat, cron and the TUI share. It is
// applied where that bridge is created, so a missing agent registry (which skips the
// cron wiring) cannot leave the flag unset.
func TestApplyBridgeSecurityEnablesSoftRules(t *testing.T) {
	br := bridge.New(t.TempDir(), "")
	applyBridgeSecurity(br, security.SecurityConfig{SoftRulesEnforced: true})
	if !br.SoftRulesEnforced() {
		t.Fatal("soft_rules_enforced=true was not applied to the bridge")
	}
}

func TestApplyBridgeSecurityLeavesSoftRulesOffByDefault(t *testing.T) {
	br := bridge.New(t.TempDir(), "")
	applyBridgeSecurity(br, security.SecurityConfig{})
	if br.SoftRulesEnforced() {
		t.Fatal("soft rules must stay off unless configured")
	}
}
