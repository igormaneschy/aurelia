package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/profiles"
	"github.com/igormaneschy/aurelia/internal/telegram"
	"github.com/igormaneschy/aurelia/internal/users"
)

func TestTUIModeBootstrapWithoutTelegram(t *testing.T) {
	a, _, cleanup := testApp(t)
	defer cleanup()

	root := t.TempDir()
	resolver := users.NewResolver(root)
	store := users.NewStore(resolver)
	profilesDir := filepath.Join(root, "profiles")
	if err := os.MkdirAll(profilesDir, 0o700); err != nil {
		t.Fatal(err)
	}
	profileResolver := profiles.NewResolverFromRegistry(nil, profilesDir, root)
	a.bot = telegram.TestBotController(profileResolver, store)
	const userID int64 = 50929027
	a.config.DefaultPersonaUserID = userID

	response := handleTUIMode(a, userID, "/mode developer")
	if !strings.Contains(response, "Perfil alterado para **developer**") {
		t.Fatalf("response = %q", response)
	}
	profile, err := store.Get(userID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if profile == nil || profile.ActiveMode != "developer" {
		t.Fatalf("profile = %#v, want developer mode", profile)
	}
}
