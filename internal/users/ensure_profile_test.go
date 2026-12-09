package users

import (
	"path/filepath"
	"testing"
)

func TestEnsureProfile(t *testing.T) {
	store := NewStore(NewResolver(filepath.Join(t.TempDir(), "root")))
	profile, err := store.EnsureProfile(42, &Profile{Name: "Desktop", IsOwner: true})
	if err != nil {
		t.Fatalf("EnsureProfile: %v", err)
	}
	if profile.UserID != 42 || profile.Name != "Desktop" || profile.Language != "pt" {
		t.Fatalf("profile = %#v", profile)
	}
	if profile.OnboardedAt.IsZero() {
		t.Fatal("OnboardedAt not set")
	}

	existing := &Profile{UserID: 42, Name: "Owner", Language: "en"}
	if err := store.Save(existing); err != nil {
		t.Fatalf("Save: %v", err)
	}
	profile, err = store.EnsureProfile(42, &Profile{Name: "Desktop"})
	if err != nil {
		t.Fatalf("EnsureProfile existing: %v", err)
	}
	if profile.Name != "Owner" || profile.Language != "en" {
		t.Fatalf("existing profile overwritten: %#v", profile)
	}
}
