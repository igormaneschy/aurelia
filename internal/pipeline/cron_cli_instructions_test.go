package pipeline

import (
	"strings"
	"testing"
)

func TestCronCLIInstructionsAdvertisesOnlyAddAndOnce(t *testing.T) {
	text := CronCLIInstructions("/opt/aurelia/bin/aurelia", 4242, 7, 123, "")
	for _, want := range []string{
		`"/opt/aurelia/bin/aurelia" cron add`,
		`"/opt/aurelia/bin/aurelia" cron once`,
		"--chat-id 4242",
		"--thread-id 7",
		"--owner-user-id 123",
		"single quotes",
		"Ativar",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("cron CLI instructions missing %q:\n%s", want, text)
		}
	}
	for _, banned := range []string{"cron list", "cron del", "cron pause", "cron resume", "/cron review", "--mcp-server", "--allow-memory-admin"} {
		if strings.Contains(text, banned) {
			t.Errorf("cron CLI instructions must not advertise %q:\n%s", banned, text)
		}
	}
}

func TestCronCLIInstructionsOmitsUnsetFlagsAndRequiresPathAndChat(t *testing.T) {
	text := CronCLIInstructions("/opt/aurelia/bin/aurelia", 4242, 0, 0, "")
	if strings.Contains(text, "--thread-id") || strings.Contains(text, "--owner-user-id") || strings.Contains(text, "--cwd") {
		t.Errorf("unset flags must be omitted:\n%s", text)
	}
	if got := CronCLIInstructions("", 4242, 0, 0, ""); got != "" {
		t.Errorf("no daemon path must advertise nothing, got:\n%s", got)
	}
	if got := CronCLIInstructions("/opt/aurelia/bin/aurelia", 0, 0, 0, ""); got != "" {
		t.Errorf("no chat must advertise nothing, got:\n%s", got)
	}
}

func TestCronCLIInstructionsCarriesSafeCwd(t *testing.T) {
	text := CronCLIInstructions("/opt/aurelia/bin/aurelia", 4242, 0, 0, "/work/my proj")
	if !strings.Contains(text, `--cwd "/work/my proj"`) {
		t.Errorf("safe cwd must be carried as --cwd:\n%s", text)
	}
}

func TestCronCLIInstructionsOmitsCwdTheMatcherRefuses(t *testing.T) {
	for _, cwd := range []string{"relative/dir", "/work/../etc", "/work/a$b", "/work/a\"b", "/work/a\\b", "/work/a\x01b", "/work/a`b"} {
		text := CronCLIInstructions("/opt/aurelia/bin/aurelia", 4242, 0, 0, cwd)
		if strings.Contains(text, "--cwd") {
			t.Errorf("cwd %q must be omitted, got:\n%s", cwd, text)
		}
		if !strings.Contains(text, "cron add") {
			t.Errorf("CLI must still be offered without the cwd flag for %q", cwd)
		}
	}
}

func TestCronNoCLIGuidanceNamesNoCLI(t *testing.T) {
	text := CronNoCLIGuidance()
	if !strings.Contains(text, "cannot schedule") || !strings.Contains(text, "agenda todo dia às 9h revisar emails") {
		t.Errorf("guidance must say scheduling is unavailable and give the chat example:\n%s", text)
	}
	if strings.Contains(text, "cron add") {
		t.Error("guidance must not name the CLI")
	}
}

func TestCronCLIGrantOnlyForBashCapableRequests(t *testing.T) {
	if got := cronCLIGrant([]string{"Read", "Write"}, "/usr/local/bin/aurelia"); got != "" {
		t.Errorf("request without Bash must get no CLI grant, got %q", got)
	}
	if got := cronCLIGrant([]string{"Read", "Bash"}, "/usr/local/bin/aurelia"); got != "/usr/local/bin/aurelia" {
		t.Errorf("Bash request must get the daemon path, got %q", got)
	}
}
