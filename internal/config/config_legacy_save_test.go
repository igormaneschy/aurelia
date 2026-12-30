package config

import "testing"

// A legacy-format file saved through the editor must be migrated once. The saved
// editor values must not be overridden by the legacy llm_provider on the next Load.
func TestSaveEditable_LegacyFileIsMigratedNotResurrected(t *testing.T) {
	t.Setenv("AURELIA_HOME", t.TempDir())
	r, cleanup := testRuntime(t)
	defer cleanup()
	writeRawAppConfig(t, r.AppConfig(), `{"llm_provider": "kimi", "llm_model": "legacy-model"}`)

	if err := SaveEditable(r, EditableConfig{LLMProvider: "anthropic", LLMModel: "new-model"}); err != nil {
		t.Fatalf("SaveEditable() error: %v", err)
	}
	cfg, err := Load(r)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.DefaultProvider != "anthropic" {
		t.Fatalf("default provider = %q after Load, want the saved anthropic (legacy kimi resurrected)", cfg.DefaultProvider)
	}
	if doc := readNumericDocument(t, r.AppConfig()); doc["llm_provider"] != nil {
		t.Fatal("legacy llm_provider key was kept in the saved file")
	}
}
