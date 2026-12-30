package config

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeRawAppConfig writes the raw app config JSON at the resolver's path.
func writeRawAppConfig(t *testing.T, path string, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

const saveFixtureJSON = `{
  "telegram_bot_token": "old-token",
  "providers": {"google": {"api_key": "g-key"}, "kimi": {"api_key": "k-old"}},
  "pipeline": {"safety_cap_minutes": 240},
  "security": {"soft_rules_enforced": true},
  "session_lifecycle": {"enabled": true, "idle_timeout_minutes": 30, "compact_after_input_tokens": 50000, "rotate_after_input_tokens": 100000},
  "observability": {"retention_days": 7},
  "future_feature": {"keep": true}
}`

// Editing fields must not drop what the editor does not own: pipeline, security,
// session lifecycle, observability and keys this version does not know.
func TestSaveEditable_PreservesUneditedFields(t *testing.T) {
	r, cleanup := testRuntime(t)
	defer cleanup()
	writeRawAppConfig(t, r.AppConfig(), saveFixtureJSON)

	if err := SaveEditable(r, EditableConfig{LLMProvider: "anthropic", LLMModel: "m", MaxIterations: 9}); err != nil {
		t.Fatalf("SaveEditable() error: %v", err)
	}

	cfg, err := Load(r)
	if err != nil {
		t.Fatalf("Load() after save error: %v", err)
	}
	if got := cfg.SafetyCapDuration(); got != 240*time.Minute {
		t.Fatalf("pipeline cap after save = %s, want 4h0m0s", got)
	}
	if !cfg.SecurityConfig.SoftRulesEnforced {
		t.Fatal("security.soft_rules_enforced was lost on save")
	}
	if cfg.SessionLifecycle.IdleTimeoutMinutes != 30 {
		t.Fatalf("session_lifecycle.idle_timeout_minutes = %d after save, want 30", cfg.SessionLifecycle.IdleTimeoutMinutes)
	}
	if got := cfg.RunlogRetentionDays(); got != 7 {
		t.Fatalf("observability.retention_days = %d after save, want 7", got)
	}
	if cfg.MaxIterations != 9 {
		t.Fatalf("edited max_iterations = %d, want 9", cfg.MaxIterations)
	}
	data, err := os.ReadFile(r.AppConfig())
	if err != nil {
		t.Fatalf("ReadFile() error: %v", err)
	}
	if !strings.Contains(string(data), "future_feature") {
		t.Fatalf("unknown top-level key was dropped on save: %s", data)
	}
}

// A provider the editor clears is removed; providers it does not own stay.
func TestSaveEditable_ClearedProviderRemovedOtherProvidersKept(t *testing.T) {
	r, cleanup := testRuntime(t)
	defer cleanup()
	writeRawAppConfig(t, r.AppConfig(), saveFixtureJSON)

	if err := SaveEditable(r, EditableConfig{LLMProvider: "kimi", LLMModel: "m", KimiAPIKey: "k-new"}); err != nil {
		t.Fatalf("SaveEditable() error: %v", err)
	}

	cfg, err := Load(r)
	if err != nil {
		t.Fatalf("Load() after save error: %v", err)
	}
	if got := cfg.ProviderAPIKey("kimi"); got != "k-new" {
		t.Fatalf("kimi key = %q, want edited value", got)
	}
	if got := cfg.ProviderAPIKey("google"); got != "" {
		t.Fatalf("google key = %q, want removed because the editor cleared it", got)
	}
}

// An existing file that cannot be decoded must not be overwritten.
func TestSaveEditable_UnreadableFileIsNotOverwritten(t *testing.T) {
	r, cleanup := testRuntime(t)
	defer cleanup()
	corrupt := []byte("{not json")
	writeRawAppConfig(t, r.AppConfig(), string(corrupt))

	if err := SaveEditable(r, EditableConfig{LLMProvider: "kimi", LLMModel: "m"}); err == nil {
		t.Fatal("SaveEditable() accepted an undecodable config file")
	}
	data, err := os.ReadFile(r.AppConfig())
	if err != nil {
		t.Fatalf("ReadFile() error: %v", err)
	}
	if !bytes.Equal(data, corrupt) {
		t.Fatalf("undecodable config was overwritten: %q", data)
	}
}

// An invalid safety cap already on disk is rejected before any write.
func TestSaveEditable_InvalidPipelineRejectedWithoutWrite(t *testing.T) {
	r, cleanup := testRuntime(t)
	defer cleanup()
	original := `{"pipeline": {"safety_cap_minutes": 14}}`
	writeRawAppConfig(t, r.AppConfig(), original)

	err := SaveEditable(r, EditableConfig{LLMProvider: "kimi", LLMModel: "m"})
	if err == nil || !strings.Contains(err.Error(), "pipeline.safety_cap_minutes") {
		t.Fatalf("SaveEditable() error = %v, want an error naming pipeline.safety_cap_minutes", err)
	}
	data, readErr := os.ReadFile(r.AppConfig())
	if readErr != nil {
		t.Fatalf("ReadFile() error: %v", readErr)
	}
	if string(data) != original {
		t.Fatalf("invalid pipeline config was written: %s", data)
	}
}

// With no file yet, a save creates a valid config from defaults.
func TestSaveEditable_MissingFileCreatesDefaults(t *testing.T) {
	r, cleanup := testRuntime(t)
	defer cleanup()

	if err := SaveEditable(r, EditableConfig{LLMProvider: "kimi", LLMModel: "m", MaxIterations: 5}); err != nil {
		t.Fatalf("SaveEditable() error: %v", err)
	}
	cfg, err := Load(r)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.MaxIterations != 5 {
		t.Fatalf("max_iterations = %d, want 5", cfg.MaxIterations)
	}
}
