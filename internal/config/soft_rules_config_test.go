package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/igormaneschy/aurelia/internal/runtime"
)

// loadSecurityFlag writes an app config with the given security section and
// returns the loaded soft-rules flag.
func loadSecurityFlag(t *testing.T, security string) bool {
	t.Helper()
	t.Setenv("AURELIA_HOME", t.TempDir())
	r, err := runtime.New()
	if err != nil {
		t.Fatalf("runtime.New: %v", err)
	}
	if security != "" {
		path := r.AppConfig()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		body := `{"security": ` + security + `}`
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := Load(r)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return cfg.SecurityConfig.SoftRulesEnforced
}

func TestSoftRulesDefaultsToFalseWhenConfigOmitsIt(t *testing.T) {
	if loadSecurityFlag(t, "") {
		t.Fatal("soft_rules_enforced must default to false")
	}
	if loadSecurityFlag(t, `{"mode": "block"}`) {
		t.Fatal("soft_rules_enforced must stay false when only mode is set")
	}
}

func TestSoftRulesExplicitTrueIsLoaded(t *testing.T) {
	if !loadSecurityFlag(t, `{"mode": "block", "soft_rules_enforced": true}`) {
		t.Fatal("explicit soft_rules_enforced=true was not loaded")
	}
}

func TestSoftRulesExplicitTrueSurvivesOmittedMode(t *testing.T) {
	// Load replaces the whole security section when mode is empty; the flag must survive that.
	if !loadSecurityFlag(t, `{"soft_rules_enforced": true}`) {
		t.Fatal("explicit soft_rules_enforced=true was lost when mode was omitted")
	}
}
