package commandresult

import (
	"encoding/json"
	"testing"
)

func TestResultShapes(t *testing.T) {
	result := New("usage", "fallback", Usage{ContextTokens: 10, ContextWindow: 100, CostUSD: 0.5})
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded["kind"] != "usage" || decoded["text"] != "fallback" {
		t.Fatalf("result = %#v", decoded)
	}
	if _, ok := decoded["data"].(map[string]any); !ok {
		t.Fatalf("data missing: %#v", decoded)
	}
}
