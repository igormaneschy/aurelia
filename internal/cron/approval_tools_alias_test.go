package cron

import (
	"slices"
	"testing"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/security"
)

// grantOpts is a request built the way the cron runtime builds one from an agent. The deny
// list is the agent's own slice, passed by reference (runtime.go:362). The runtime replaces the
// allow list before the grant (runtime.go:517); the helper still must not write into it.
func grantOpts(allowed, denied []string) *bridge.RequestOptions {
	return &bridge.RequestOptions{
		AllowedTools:    allowed,
		DisallowedTools: denied,
		Security:        &bridge.SecurityContext{Profile: string(security.ProfileExecuteSafe)},
	}
}

// TestCronGrantLeavesAgentDenyListBackingArray: an agent deny-list with spare capacity must
// not be written past its length by a job's grant.
func TestCronGrantLeavesAgentDenyListBackingArray(t *testing.T) {
	agentDeny := make([]string, 1, 8)
	agentDeny[0] = "Bash"
	if err := applyCronCapabilityGrant(grantOpts(nil, agentDeny), CronJob{}, ""); err != nil {
		t.Fatal(err)
	}
	for i, name := range agentDeny[:cap(agentDeny)] {
		if i > 0 && name != "" {
			t.Fatalf("grant wrote %q into the agent deny-list backing array at %d", name, i)
		}
	}
}

// TestCronGrantsDoNotOverwriteEachOthersDenials: two jobs on one agent, run one after the
// other. The first job's denial of mcp must survive the second job's grant of admin tools.
func TestCronGrantsDoNotOverwriteEachOthersDenials(t *testing.T) {
	agentDeny := make([]string, 1, 8)
	agentDeny[0] = "Bash"
	first := grantOpts(nil, agentDeny)
	if err := applyCronCapabilityGrant(first, CronJob{}, ""); err != nil {
		t.Fatal(err)
	}
	second := grantOpts(nil, agentDeny)
	if err := applyCronCapabilityGrant(second, CronJob{AllowMemoryAdmin: true}, ""); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(first.DisallowedTools, "mcp") {
		t.Fatalf("first job lost its mcp denial: %v", first.DisallowedTools)
	}
}

// TestCronGrantLeavesAgentAllowListUnchanged: hardening of the helper contract. Removing a name
// must not write the input allow-list. Production does not share it (runtime.go:517), so this
// is not a production corruption.
func TestCronGrantLeavesAgentAllowListUnchanged(t *testing.T) {
	agentAllowed := []string{"Read", "mcp", "Write"}
	if err := applyCronCapabilityGrant(grantOpts(agentAllowed, nil), CronJob{}, ""); err != nil {
		t.Fatal(err)
	}
	if want := []string{"Read", "mcp", "Write"}; !slices.Equal(agentAllowed, want) {
		t.Fatalf("agent allow-list changed to %v", agentAllowed)
	}
}

func TestRemoveToolNamesDoesNotWriteItsInput(t *testing.T) {
	input := []string{"Read", "mcp", "Write"}
	out := removeToolNames(input, "mcp")
	if !slices.Equal(input, []string{"Read", "mcp", "Write"}) {
		t.Fatalf("input changed to %v", input)
	}
	if !slices.Equal(out, []string{"Read", "Write"}) {
		t.Fatalf("result %v", out)
	}
}

// TestToolNameHelpersKeepNilAndEmpty: nil stays nil (the SDK default path depends on it),
// and an empty non-nil list stays non-nil.
func TestToolNameHelpersKeepNilAndEmpty(t *testing.T) {
	if got := removeToolNames(nil, "mcp"); got != nil {
		t.Fatalf("remove on nil returned %#v", got)
	}
	if got := appendToolNames(nil); got != nil {
		t.Fatalf("append with no names on nil returned %#v", got)
	}
	if got := removeToolNames([]string{}, "mcp"); got == nil || len(got) != 0 {
		t.Fatalf("remove on empty returned %#v", got)
	}
	if got := appendToolNames(nil, "mcp"); !slices.Equal(got, []string{"mcp"}) {
		t.Fatalf("append on nil returned %v", got)
	}
}
