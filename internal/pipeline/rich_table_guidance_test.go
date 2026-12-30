package pipeline

import (
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/config"
	"github.com/igormaneschy/aurelia/internal/observability"
)

// promptFor assembles the real system prompt through NewService, the path the Telegram and TUI
// pipelines use.
func promptFor(t *testing.T, entryPoint string, richOn bool) string {
	t.Helper()
	svc := NewService(Config{AppConfig: &config.AppConfig{RichMessages: richOn}, EntryPoint: entryPoint})
	prompt, err := svc.BuildSystemPrompt("oi", nil, 1, 2, 0, 3, true)
	if err != nil {
		t.Fatalf("BuildSystemPrompt(%q): %v", entryPoint, err)
	}
	return prompt
}

// The table rule follows the Telegram context block: with rich_messages on, every entrypoint that gets
// that block gets the rule, and the TUI does not. With the flag off, the prompt is the same as with the
// rule removed. An unknown or empty entrypoint is normalised to Telegram by NewService.
func TestRichTableGuidanceFollowsTelegramBlockOnly(t *testing.T) {
	guidance := (&Service{config: &config.AppConfig{RichMessages: true}}).richTableGuidance()
	if guidance == "" {
		t.Fatal("guidance text is empty with the flag on")
	}
	cases := []struct {
		name          string
		entryPoint    string
		telegramBlock bool
	}{
		{"telegram", observability.EntryPointTelegram, true},
		{"empty entrypoint normalises to telegram", "", true},
		{"unknown name normalises to telegram", "rune", true},
		{"tui, the Rune IPC path (tui_handler.go:322, 899)", observability.EntryPointTUI, false},
	}
	for _, tc := range cases {
		on := promptFor(t, tc.entryPoint, true)
		off := promptFor(t, tc.entryPoint, false)
		if got := strings.Contains(on, "## Telegram Context"); got != tc.telegramBlock {
			t.Errorf("%s: Telegram block present=%v, want %v", tc.name, got, tc.telegramBlock)
		}
		if got := strings.Contains(on, guidance); got != tc.telegramBlock {
			t.Errorf("%s: guidance present with flag on=%v, want %v", tc.name, got, tc.telegramBlock)
		}
		if strings.Contains(off, "### Tables") {
			t.Errorf("%s: guidance present with flag off", tc.name)
		}
		if tc.telegramBlock && strings.Replace(on, guidance, "", 1) != off {
			t.Errorf("%s: flag on differs from flag off by more than the guidance", tc.name)
		}
		if !tc.telegramBlock && on != off {
			t.Errorf("%s: flag changes the prompt although the guidance does not apply", tc.name)
		}
	}
}
