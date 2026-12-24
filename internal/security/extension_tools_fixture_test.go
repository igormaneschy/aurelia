package security

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The bridge classifies every name in bridge/testdata/extension-tools.json. Each
// name the Go profiles grant must be in that fixture, so a new grant without a
// policy entry fails here first.
func TestGrantedExtensionToolsAreInBridgeFixture(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "bridge", "testdata", "extension-tools.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture []string
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	known := make(map[string]bool, len(fixture))
	for _, name := range fixture {
		known[name] = true
	}
	for _, p := range []CapabilityProfile{ProfileObserve, ProfileReadOnly, ProfileEditProject, ProfileExecuteSafe, ProfilePrivileged} {
		for _, name := range ProfileExtensionTools(p) {
			if !known[name] {
				t.Fatalf("extension tool %q granted by profile %s has no entry in bridge/testdata/extension-tools.json", name, p)
			}
		}
	}
}
