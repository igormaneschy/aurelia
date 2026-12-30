package config

import (
	"encoding/json"
	"os"
	"testing"
)

func readSavedDocument(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("saved file is not JSON: %v", err)
	}
	return doc
}

func objectAt(t *testing.T, parent map[string]any, key string) map[string]any {
	t.Helper()
	obj, ok := parent[key].(map[string]any)
	if !ok {
		t.Fatalf("%s is missing or not an object: %v", key, parent[key])
	}
	return obj
}

// Keys the editor does not own survive at any depth: nested unknown security
// fields, a pipeline object exactly as written, and provider fields such as
// base_url. Only the cleared api_key is removed.
func TestSaveEditable_PreservesNestedUnknownAndUneditedFields(t *testing.T) {
	r, cleanup := testRuntime(t)
	defer cleanup()
	writeRawAppConfig(t, r.AppConfig(), `{
  "pipeline": {"safety_cap_minutes": 240, "future_pipeline": {"k": true}},
  "security": {"soft_rules_enforced": true, "future": {"deep": [1, {"x": "y"}]}},
  "providers": {"zai": {"api_key": "z-key", "base_url": "https://zai.example", "extra": {"a": 1}}}
}`)

	if err := SaveEditable(r, EditableConfig{LLMProvider: "kimi", LLMModel: "m", ZAIAPIKey: ""}); err != nil {
		t.Fatalf("SaveEditable() error: %v", err)
	}

	doc := readSavedDocument(t, r.AppConfig())
	security := objectAt(t, doc, "security")
	future := objectAt(t, security, "future")
	if deep, ok := future["deep"].([]any); !ok || len(deep) != 2 {
		t.Fatalf("security.future.deep = %v, want the two original elements", future["deep"])
	}
	pipeline := objectAt(t, doc, "pipeline")
	if pipeline["safety_cap_minutes"] != float64(240) || objectAt(t, pipeline, "future_pipeline")["k"] != true {
		t.Fatalf("pipeline was rewritten: %v", pipeline)
	}
	zai := objectAt(t, objectAt(t, doc, "providers"), "zai")
	if zai["api_key"] != "" {
		t.Fatalf("cleared zai api_key = %v, want empty", zai["api_key"])
	}
	if zai["base_url"] != "https://zai.example" || objectAt(t, zai, "extra")["a"] != float64(1) {
		t.Fatalf("zai provider fields were lost: %v", zai)
	}
}

// An intentional clear writes the empty value rather than skipping the key.
func TestSaveEditable_IntentionalClearWritesEmptyValue(t *testing.T) {
	r, cleanup := testRuntime(t)
	defer cleanup()
	writeRawAppConfig(t, r.AppConfig(), `{"telegram_bot_token": "old-token"}`)

	if err := SaveEditable(r, EditableConfig{LLMProvider: "kimi", LLMModel: "m"}); err != nil {
		t.Fatalf("SaveEditable() error: %v", err)
	}
	doc := readSavedDocument(t, r.AppConfig())
	if token, ok := doc["telegram_bot_token"]; !ok || token != "" {
		t.Fatalf("telegram_bot_token = %v (present %t), want an explicit empty value", token, ok)
	}
}

// Saving never invents a pipeline object; an absent key stays absent.
func TestSaveEditable_DoesNotAddPipelineWhenAbsent(t *testing.T) {
	r, cleanup := testRuntime(t)
	defer cleanup()
	writeRawAppConfig(t, r.AppConfig(), `{"telegram_bot_token": "t"}`)

	if err := SaveEditable(r, EditableConfig{LLMProvider: "kimi", LLMModel: "m"}); err != nil {
		t.Fatalf("SaveEditable() error: %v", err)
	}
	if doc := readSavedDocument(t, r.AppConfig()); doc["pipeline"] != nil {
		t.Fatalf("pipeline key added on save: %v", doc["pipeline"])
	}
}

// A providers value of the wrong type is rejected without any write.
func TestSaveEditable_NonObjectProvidersRejectedWithoutWrite(t *testing.T) {
	r, cleanup := testRuntime(t)
	defer cleanup()
	original := `{"providers": "oops"}`
	writeRawAppConfig(t, r.AppConfig(), original)

	if err := SaveEditable(r, EditableConfig{KimiAPIKey: "k"}); err == nil {
		t.Fatal("SaveEditable() accepted providers that are not an object")
	}
	data, err := os.ReadFile(r.AppConfig())
	if err != nil {
		t.Fatalf("ReadFile() error: %v", err)
	}
	if string(data) != original {
		t.Fatalf("file changed on rejected save: %s", data)
	}
}
