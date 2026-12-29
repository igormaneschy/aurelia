package config

import (
	"encoding/json"
	"testing"
)

// TestRichMessagesDefaultOff: a config without the key keeps rich messages off, and the key is read.
func TestRichMessagesDefaultOff(t *testing.T) {
	var cfg AppConfig
	if err := json.Unmarshal([]byte(`{"telegram_bot_token":"x"}`), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.RichMessages {
		t.Fatal("rich_messages must default to off")
	}
	if err := json.Unmarshal([]byte(`{"rich_messages":true}`), &cfg); err != nil {
		t.Fatal(err)
	}
	if !cfg.RichMessages {
		t.Fatal("rich_messages key is not read")
	}
}
