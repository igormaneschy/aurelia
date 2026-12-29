package pipeline

import (
	"slices"
	"testing"

	"github.com/igormaneschy/aurelia/internal/profiles"
)

// profileWithSpareCapacity returns a profile whose deny-list has one element and room
// for eight, the shape append leaves when a list grows through a slice of capacity 8.
func profileWithSpareCapacity() *profiles.PromptProfile {
	deny := make([]string, 1, 8)
	deny[0] = "WebFetch"
	return &profiles.PromptProfile{Name: "alias-test", DisallowedTools: deny}
}

// TestChatScopeLeavesProfileBackingArrayAlone guards AUD-06: a chat without a working
// directory adds its denials to the scope, and that must not write into the profile's
// backing array, including the spare capacity past its length.
func TestChatScopeLeavesProfileBackingArrayAlone(t *testing.T) {
	pp := profileWithSpareCapacity()
	svc := &Service{botCwd: "/bot"}

	scope := svc.chatScope(pp, 1, 0, 1, true)

	if got := len(pp.DisallowedTools); got != 1 {
		t.Fatalf("profile deny-list length changed to %d", got)
	}
	backing := pp.DisallowedTools[:cap(pp.DisallowedTools)]
	for i := 1; i < len(backing); i++ {
		if backing[i] != "" {
			t.Fatalf("chat scope wrote %q into profile backing array at %d", backing[i], i)
		}
	}
	for _, want := range chatModeDisallowedTools {
		if !slices.Contains(scope.DisallowedTools, want) {
			t.Fatalf("scope lost chat-mode denial %q: %v", want, scope.DisallowedTools)
		}
	}
}

// TestChatScopeConcurrentScopesOnOneProfile runs two chat scopes on one profile. A
// start channel releases both goroutines together, so no sleep is needed and the race
// detector sees the accesses without a happens-before edge between them.
func TestChatScopeConcurrentScopesOnOneProfile(t *testing.T) {
	pp := profileWithSpareCapacity()
	svc := &Service{botCwd: "/bot"}
	start := make(chan struct{})
	results := make(chan chatScope, 2)
	for i := 0; i < 2; i++ {
		go func(chatID int64) {
			<-start
			results <- svc.chatScope(pp, chatID, 0, 1, true)
		}(int64(i + 1))
	}
	close(start)
	for i := 0; i < 2; i++ {
		scope := <-results
		for _, want := range chatModeDisallowedTools {
			if !slices.Contains(scope.DisallowedTools, want) {
				t.Fatalf("concurrent scope lost denial %q: %v", want, scope.DisallowedTools)
			}
		}
	}
	if got := pp.DisallowedTools; len(got) != 1 || got[0] != "WebFetch" {
		t.Fatalf("profile deny-list changed: %v", got)
	}
}
