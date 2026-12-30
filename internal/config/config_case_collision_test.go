package config

import (
	"os"
	"strings"
	"testing"
	"time"
)

const caseCollisionFixture = `{
  "Security": {"soft_rules_enforced": true, "future": {"from_upper": 1}},
  "security": {"Mode": "warn", "Soft_Rules_Enforced": false, "future": {"from_lower": 2}},
  "Providers": {
    "ZAI": {"API_KEY": "old-zai-secret", "Base_URL": "https://zai.example", "extra": {"a": 1}},
    "Kimi": {"API_KEY": "old-kimi-secret"}
  },
  "Telegram_Bot_Token": "old-telegram-secret",
  "Default_Provider": "",
  "Default_Model": "",
  "Max_Iterations": 0
}`

func caseCollisionEditable() EditableConfig {
	return EditableConfig{LLMProvider: "anthropic", LLMModel: "m", ZAIAPIKey: "", KimiAPIKey: "new-kimi"}
}

// Case variants of modelled keys and provider names collapse to canonical keys,
// clearing old secrets and keeping the effective typed values from the collision.
func TestSaveEditable_CaseVariantCollisionsCanonicalizeAndClearSecrets(t *testing.T) {
	r, cleanup := testRuntime(t)
	defer cleanup()
	writeRawAppConfig(t, r.AppConfig(), caseCollisionFixture)

	if err := SaveEditable(r, caseCollisionEditable()); err != nil {
		t.Fatalf("SaveEditable() error: %v", err)
	}
	saved := string(mustRead(t, r.AppConfig()))
	for _, secret := range []string{"old-zai-secret", "old-kimi-secret", "old-telegram-secret"} {
		if strings.Contains(saved, secret) {
			t.Fatalf("saved config still contains cleared secret %q: %s", secret, saved)
		}
	}
	variants := []string{`"Security"`, `"Providers"`, `"ZAI"`, `"Kimi"`, `"Telegram_Bot_Token"`, `"Default_Provider"`, `"Default_Model"`, `"Max_Iterations"`, `"Soft_Rules_Enforced"`, `"API_KEY"`, `"Base_URL"`}
	for _, variant := range variants {
		if strings.Contains(saved, variant) {
			t.Fatalf("saved config kept non-canonical key %s: %s", variant, saved)
		}
	}

	cfg, err := Load(r)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.SecurityConfig.Mode != "warn" || cfg.SecurityConfig.SoftRulesEnforced {
		t.Fatalf("security = mode %q soft %t, want warn/false from the last collision variant", cfg.SecurityConfig.Mode, cfg.SecurityConfig.SoftRulesEnforced)
	}
	if got := cfg.ProviderAPIKey("zai"); got != "" {
		t.Fatalf("zai key = %q, want cleared", got)
	}
	if got := cfg.ProviderBaseURL("zai"); got != "https://zai.example" {
		t.Fatalf("zai base_url = %q, want preserved", got)
	}
	if got := cfg.ProviderAPIKey("kimi"); got != "new-kimi" {
		t.Fatalf("kimi key = %q, want edited value", got)
	}
	if cfg.TelegramBotToken != "" {
		t.Fatalf("telegram token = %q, want cleared", cfg.TelegramBotToken)
	}
}

// Unknown data from both collision variants survives and a second save is stable.
func TestSaveEditable_CaseVariantCollisionsPreserveUnknownDataAndStayStable(t *testing.T) {
	r, cleanup := testRuntime(t)
	defer cleanup()
	writeRawAppConfig(t, r.AppConfig(), caseCollisionFixture)

	if err := SaveEditable(r, caseCollisionEditable()); err != nil {
		t.Fatalf("SaveEditable() error: %v", err)
	}
	first := mustRead(t, r.AppConfig())
	doc := readNumericDocument(t, r.AppConfig())
	if numberAt(t, doc, "security", "future", "from_upper") != "1" || numberAt(t, doc, "security", "future", "from_lower") != "2" {
		t.Fatalf("security.future = %v, want unknown keys from both case variants", objectAt(t, objectAt(t, doc, "security"), "future"))
	}
	zai := objectAt(t, objectAt(t, doc, "providers"), "zai")
	if numberAt(t, zai, "extra", "a") != "1" {
		t.Fatalf("providers.zai.extra = %v, want preserved unknown data", zai["extra"])
	}
	if zai["api_key"] != "" {
		t.Fatalf("providers.zai.api_key = %v, want explicit empty clear", zai["api_key"])
	}

	if err := SaveEditable(r, caseCollisionEditable()); err != nil {
		t.Fatalf("second SaveEditable() error: %v", err)
	}
	if got := string(mustRead(t, r.AppConfig())); got != string(first) {
		t.Fatalf("second save changed the canonical document:\nfirst:  %s\nsecond: %s", first, got)
	}
}

// Load canonicalizes case variants when it rewrites a sparse config and keeps
// explicit auto-model values empty through that rewrite.
func TestLoad_CaseVariantRewriteCanonicalizesAndKeepsAutoModel(t *testing.T) {
	r, cleanup := testRuntime(t)
	defer cleanup()
	writeRawAppConfig(t, r.AppConfig(), `{
  "Default_Provider": "",
  "Default_Model": "",
  "Max_Iterations": 0,
  "Security": {"soft_rules_enforced": true, "future": {"ratio": 1.50}},
  "Pipeline": {"safety_cap_minutes": 240}
}`)

	cfg, err := Load(r)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if !cfg.IsModelAuto() {
		t.Fatalf("explicit auto model was lost: provider=%q model=%q", cfg.DefaultProvider, cfg.DefaultModel)
	}
	if !cfg.SecurityConfig.SoftRulesEnforced || cfg.SafetyCapDuration() != 240*time.Minute {
		t.Fatalf("typed values changed: security=%+v cap=%s", cfg.SecurityConfig, cfg.SafetyCapDuration())
	}
	afterFirst := string(mustRead(t, r.AppConfig()))
	for _, variant := range []string{`"Security"`, `"Pipeline"`, `"Default_Provider"`, `"Default_Model"`, `"Max_Iterations"`} {
		if strings.Contains(afterFirst, variant) {
			t.Fatalf("Load rewrite kept non-canonical key %s: %s", variant, afterFirst)
		}
	}
	doc := readNumericDocument(t, r.AppConfig())
	if got := numberAt(t, doc, "security", "future", "ratio"); got != "1.50" {
		t.Fatalf("security.future.ratio = %s, want exact 1.50", got)
	}
	if _, err := Load(r); err != nil {
		t.Fatalf("second Load() error: %v", err)
	}
	if got := string(mustRead(t, r.AppConfig())); got != afterFirst {
		t.Fatalf("second Load rewrote canonical config:\nfirst:  %s\nsecond: %s", afterFirst, got)
	}
}

// When duplicate provider names differ only by case, the canonical key wins and
// unknown data from both variants is merged, without keeping either old secret.
func TestSaveEditable_ProviderNameCollisionKeepsCanonicalValue(t *testing.T) {
	r, cleanup := testRuntime(t)
	defer cleanup()
	writeRawAppConfig(t, r.AppConfig(), `{
  "providers": {
    "ZAI": {"api_key": "upper-secret", "base_url": "https://upper.example", "extra": {"u": 1}},
    "zai": {"api_key": "lower-secret", "base_url": "https://lower.example", "extra": {"l": 2}}
  }
}`)

	if err := SaveEditable(r, EditableConfig{LLMProvider: "kimi", LLMModel: "m", ZAIAPIKey: "new-zai"}); err != nil {
		t.Fatalf("SaveEditable() error: %v", err)
	}
	saved := string(mustRead(t, r.AppConfig()))
	for _, secret := range []string{"upper-secret", "lower-secret"} {
		if strings.Contains(saved, secret) {
			t.Fatalf("saved config kept old provider secret %q: %s", secret, saved)
		}
	}
	cfg, err := Load(r)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.ProviderAPIKey("zai") != "new-zai" || cfg.ProviderBaseURL("zai") != "https://lower.example" {
		t.Fatalf("zai = key %q base %q, want edited key and canonical variant base", cfg.ProviderAPIKey("zai"), cfg.ProviderBaseURL("zai"))
	}
	doc := readNumericDocument(t, r.AppConfig())
	zai := objectAt(t, objectAt(t, doc, "providers"), "zai")
	extra := objectAt(t, zai, "extra")
	if numberAt(t, extra, "u") != "1" || numberAt(t, extra, "l") != "2" {
		t.Fatalf("providers.zai.extra = %v, want unknown keys from both variants", extra)
	}
}

// testRuntime must root the resolver in a fresh temporary AURELIA_HOME so no
// test can touch the real app config.
func TestTestRuntime_IsolatesAURELIAHome(t *testing.T) {
	r, cleanup := testRuntime(t)
	defer cleanup()
	home := os.Getenv("AURELIA_HOME")
	if home == "" || !strings.HasPrefix(r.AppConfig(), home+string(os.PathSeparator)) {
		t.Fatalf("AURELIA_HOME = %q, AppConfig = %q; want isolated temp home", home, r.AppConfig())
	}
	if _, err := os.Stat(home); err != nil {
		t.Fatalf("temporary AURELIA_HOME %q is not accessible: %v", home, err)
	}
}
