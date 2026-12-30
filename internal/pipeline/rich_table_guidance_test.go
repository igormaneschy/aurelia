package pipeline

import (
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/config"
	"github.com/igormaneschy/aurelia/internal/observability"
)

// The table rule reaches Telegram chat answers only, and only when rich_messages is on.
func TestRichTableGuidanceOnlyForTelegramWithFlag(t *testing.T) {
	on := &Service{config: &config.AppConfig{RichMessages: true}}
	off := &Service{config: &config.AppConfig{}}
	const marker = "Use a table only for short values"
	cases := []struct {
		name  string
		bc    *Service
		entry string
		want  bool
	}{
		{"telegram with flag", on, observability.EntryPointTelegram, true},
		{"empty entrypoint is telegram", on, "", true},
		{"flag off", off, observability.EntryPointTelegram, false},
		{"tui", on, observability.EntryPointTUI, false},
		{"cron", on, observability.EntryPointCron, false},
		{"unknown surface", on, "rune", false},
		{"no config", &Service{}, observability.EntryPointTelegram, false},
	}
	for _, tc := range cases {
		if got := strings.Contains(tc.bc.richTableGuidance(tc.entry), marker); got != tc.want {
			t.Errorf("%s: guidance present=%v, want %v", tc.name, got, tc.want)
		}
	}
}
