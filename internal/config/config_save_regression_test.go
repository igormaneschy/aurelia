package config

import (
	"strings"
	"testing"
)

// Clearing a provider's API key must keep its unknown raw fields even when the
// key was the only modelled field, without bringing the old secret back.
func TestSaveEditable_ProviderOnlyExtraSurvivesClearedAPIKey(t *testing.T) {
	r, cleanup := testRuntime(t)
	defer cleanup()
	writeRawAppConfig(t, r.AppConfig(), `{
  "providers": {"zai": {"api_key": "old-zai-secret", "extra": {"keep": 1}}}
}`)

	editable := EditableConfig{LLMProvider: "kimi", LLMModel: "m", ZAIAPIKey: ""}
	if err := SaveEditable(r, editable); err != nil {
		t.Fatalf("SaveEditable() error: %v", err)
	}
	saved := string(mustRead(t, r.AppConfig()))
	if strings.Contains(saved, "old-zai-secret") {
		t.Fatalf("saved config resurrected cleared secret: %s", saved)
	}
	doc := readNumericDocument(t, r.AppConfig())
	zai := objectAt(t, objectAt(t, doc, "providers"), "zai")
	if numberAt(t, zai, "extra", "keep") != "1" {
		t.Fatalf("providers.zai.extra = %v, want preserved unknown data", zai["extra"])
	}
	if key, present := zai["api_key"]; present && key != "" {
		t.Fatalf("providers.zai.api_key = %v, want cleared or absent", key)
	}

	cfg, err := Load(r)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.ProviderAPIKey("zai") != "" {
		t.Fatalf("zai key = %q after Load, want cleared", cfg.ProviderAPIKey("zai"))
	}
	if err := SaveEditable(r, editable); err != nil {
		t.Fatalf("second SaveEditable() error: %v", err)
	}
	doc = readNumericDocument(t, r.AppConfig())
	zai = objectAt(t, objectAt(t, doc, "providers"), "zai")
	if numberAt(t, zai, "extra", "keep") != "1" {
		t.Fatalf("providers.zai.extra lost on second save: %v", zai)
	}
}

// A mixed file with modern providers plus legacy keys must not fall back to
// legacy migration after the editor clears the last provider. Legacy aliases
// are recognized case-insensitively and removed on normalized write.
func TestSaveEditable_ClearingLastProviderDoesNotReactivateLegacyAliases(t *testing.T) {
	r, cleanup := testRuntime(t)
	defer cleanup()
	writeRawAppConfig(t, r.AppConfig(), `{
  "providers": {"kimi": {"api_key": "modern-key"}},
  "default_provider": "kimi",
  "default_model": "modern-model",
  "LLM_Provider": "anthropic",
  "LLM_Model": "legacy-model",
  "Anthropic_API_Key": "legacy-secret",
  "KIMI_API_KEY": "legacy-kimi-secret"
}`)

	if err := SaveEditable(r, EditableConfig{LLMProvider: "kimi", LLMModel: "modern-model", KimiAPIKey: ""}); err != nil {
		t.Fatalf("SaveEditable() error: %v", err)
	}
	saved := string(mustRead(t, r.AppConfig()))
	for _, leaked := range []string{"legacy-model", "legacy-secret", "legacy-kimi-secret", "LLM_Provider", "LLM_Model", "Anthropic_API_Key", "KIMI_API_KEY"} {
		if strings.Contains(saved, leaked) {
			t.Fatalf("saved mixed config kept legacy data %q: %s", leaked, saved)
		}
	}
	cfg, err := Load(r)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.DefaultProvider != "kimi" || cfg.DefaultModel != "modern-model" {
		t.Fatalf("legacy reactivated: provider=%q model=%q", cfg.DefaultProvider, cfg.DefaultModel)
	}
	if cfg.ProviderAPIKey("kimi") != "" {
		t.Fatalf("kimi key = %q, want cleared", cfg.ProviderAPIKey("kimi"))
	}
	if cfg.ProviderAPIKey("anthropic") != "" {
		t.Fatalf("anthropic key = %q, want legacy key excluded", cfg.ProviderAPIKey("anthropic"))
	}
}
