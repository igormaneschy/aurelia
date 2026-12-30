package config

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// readNumericDocument decodes the file keeping numbers exact, so 1.50 stays "1.50".
func readNumericDocument(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error: %v", err)
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("saved file is not JSON: %v", err)
	}
	return doc
}

func numberAt(t *testing.T, doc map[string]any, path ...string) string {
	t.Helper()
	var cur any = doc
	for _, key := range path {
		obj, ok := cur.(map[string]any)
		if !ok {
			t.Fatalf("%v: %s is not an object", path, key)
		}
		cur = obj[key]
	}
	num, ok := cur.(json.Number)
	if !ok {
		t.Fatalf("%v = %v, want a number", path, cur)
	}
	return num.String()
}

const rewriteFixture = `{
  "max_iterations": 0,
  "pipeline": {"safety_cap_minutes": 240, "future_pipeline": {"big": 12345678901234567890}},
  "security": {"soft_rules_enforced": true, "future": {"ratio": 1.50, "deep": [{"n": 1e3}]}},
  "providers": {"zai": {"api_key": "z-key", "base_url": "https://zai.example", "extra": {"f": 2.0}}},
  "future_feature": {"keep": 9007199254740993}
}`

// A sparse file loaded directly is rewritten by Load: unknown keys at every depth
// and their exact numeric text survive, and a second Load changes nothing.
func TestLoadRewrite_KeepsNestedUnknownKeysAndExactNumbers(t *testing.T) {
	t.Setenv("AURELIA_HOME", t.TempDir())
	r, cleanup := testRuntime(t)
	defer cleanup()
	writeRawAppConfig(t, r.AppConfig(), rewriteFixture)
	before := mustRead(t, r.AppConfig())

	if _, err := Load(r); err != nil {
		t.Fatalf("first Load() error: %v", err)
	}
	afterFirst := mustRead(t, r.AppConfig())
	if bytes.Equal(before, afterFirst) {
		t.Fatal("first Load did not rewrite the sparse file, so the rewrite path is untested")
	}
	cfg, err := Load(r)
	if err != nil {
		t.Fatalf("second Load() error: %v", err)
	}
	if !bytes.Equal(afterFirst, mustRead(t, r.AppConfig())) {
		t.Fatal("second Load rewrote the file: normalization is not idempotent")
	}
	doc := readNumericDocument(t, r.AppConfig())
	for _, c := range []struct {
		want string
		path []string
	}{
		{"1.50", []string{"security", "future", "ratio"}},
		{"1e3", []string{"security", "future", "deep"}},
		{"2.0", []string{"providers", "zai", "extra", "f"}},
		{"12345678901234567890", []string{"pipeline", "future_pipeline", "big"}},
		{"9007199254740993", []string{"future_feature", "keep"}},
		{"240", []string{"pipeline", "safety_cap_minutes"}},
	} {
		if c.path[0] == "security" && c.path[1] == "future" && c.path[2] == "deep" {
			deep := doc["security"].(map[string]any)["future"].(map[string]any)["deep"].([]any)
			if got := deep[0].(map[string]any)["n"].(json.Number).String(); got != c.want {
				t.Fatalf("security.future.deep[0].n = %s, want %s", got, c.want)
			}
			continue
		}
		if got := numberAt(t, doc, c.path...); got != c.want {
			t.Fatalf("%v = %s, want %s", c.path, got, c.want)
		}
	}
	if cfg.SafetyCapDuration() != 240*time.Minute || !cfg.SecurityConfig.SoftRulesEnforced {
		t.Fatal("typed values changed through the rewrite")
	}
}

// SaveEditable then Load (twice): the cleared secret never returns, the edited
// value and the untouched nested numbers stay exact.
func TestSaveEditableThenLoad_ClearedSecretStaysClearedAcrossLoads(t *testing.T) {
	t.Setenv("AURELIA_HOME", t.TempDir())
	r, cleanup := testRuntime(t)
	defer cleanup()
	writeRawAppConfig(t, r.AppConfig(), rewriteFixture)

	if err := SaveEditable(r, EditableConfig{LLMProvider: "kimi", LLMModel: "m", ZAIAPIKey: "", KimiAPIKey: "k-new"}); err != nil {
		t.Fatalf("SaveEditable() error: %v", err)
	}
	if _, err := Load(r); err != nil {
		t.Fatalf("first Load() error: %v", err)
	}
	cfg, err := Load(r)
	if err != nil {
		t.Fatalf("second Load() error: %v", err)
	}
	if got := cfg.ProviderAPIKey("zai"); got != "" {
		t.Fatalf("cleared zai key came back as %q", got)
	}
	if got := cfg.ProviderAPIKey("kimi"); got != "k-new" {
		t.Fatalf("kimi key = %q, want the edited value", got)
	}
	doc := readNumericDocument(t, r.AppConfig())
	if got := numberAt(t, doc, "security", "future", "ratio"); got != "1.50" {
		t.Fatalf("security.future.ratio = %s after save and loads, want 1.50", got)
	}
	if got := numberAt(t, doc, "future_feature", "keep"); got != "9007199254740993" {
		t.Fatalf("future_feature.keep = %s, want exact 9007199254740993", got)
	}
	if strings.Contains(string(mustRead(t, r.AppConfig())), "z-key") {
		t.Fatal("cleared zai secret still present in the file")
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error: %v", err)
	}
	return data
}
