package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/igormaneschy/aurelia/internal/runtime"
)

// writeRichAppJSON writes an app.json with rich_messages on, as an operator would.
func writeRichAppJSON(t *testing.T) *runtime.PathResolver {
	t.Helper()
	t.Setenv("AURELIA_HOME", t.TempDir())
	r, err := runtime.New()
	if err != nil {
		t.Fatalf("runtime.New() unexpected error: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(r.AppConfig()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.AppConfig(), []byte(`{"telegram_bot_token":"abc","rich_messages":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return r
}

// The daemon reads app.json through Load, so rich_messages must reach the AppConfig it returns.
func TestRichMessagesLoadedFromAppJSON(t *testing.T) {
	cfg, err := Load(writeRichAppJSON(t))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.RichMessages {
		t.Fatal("rich_messages in app.json is ignored by Load")
	}
}

// Saving the editable subset (onboarding) rewrites app.json; it must not drop the key.
func TestRichMessagesSurvivesSaveEditable(t *testing.T) {
	r := writeRichAppJSON(t)
	editable, err := LoadEditable(r)
	if err != nil {
		t.Fatalf("LoadEditable: %v", err)
	}
	if err := SaveEditable(r, *editable); err != nil {
		t.Fatalf("SaveEditable: %v", err)
	}
	cfg, err := Load(r)
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if !cfg.RichMessages {
		t.Fatal("SaveEditable dropped rich_messages from app.json")
	}
}
