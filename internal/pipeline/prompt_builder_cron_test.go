package pipeline

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/observability"
	"github.com/igormaneschy/aurelia/internal/profiles"
	"github.com/igormaneschy/aurelia/internal/session"
)

const cronTestCLI = "/usr/local/bin/aurelia"

func cronPromptService(entry, exePath string) *Service {
	return &Service{sessions: session.NewStore(), botCwd: "/bot/root", exePath: exePath, entryPoint: entry}
}

func cronGrantedProfile() *profiles.PromptProfile {
	return &profiles.PromptProfile{Cwd: "/work/proj", CapabilityProfile: "execute_safe"}
}

func systemPromptFor(t *testing.T, svc *Service, pp *profiles.PromptProfile, threadID int) string {
	t.Helper()
	prompt, err := svc.buildSystemPrompt("oi", pp, 4242, 1, threadID, 100, false)
	if err != nil {
		t.Fatalf("buildSystemPrompt: %v", err)
	}
	return prompt
}

func TestChatPromptOffersCLIWithCwdAndThread(t *testing.T) {
	prompt := systemPromptFor(t, cronPromptService(observability.EntryPointTelegram, cronTestCLI), cronGrantedProfile(), 7)
	for _, want := range []string{`"/usr/local/bin/aurelia" cron add`, `"/usr/local/bin/aurelia" cron once`, "--chat-id 4242", "--thread-id 7", `--cwd "/work/proj"`} {
		if !strings.Contains(prompt, want) {
			t.Errorf("granted prompt missing %q", want)
		}
	}
	if strings.Contains(prompt, "cannot schedule") {
		t.Error("granted prompt must not carry the no-CLI guidance")
	}
}

func TestChatPromptOmitsThreadFlagForThreadZero(t *testing.T) {
	prompt := systemPromptFor(t, cronPromptService(observability.EntryPointTelegram, cronTestCLI), cronGrantedProfile(), 0)
	if strings.Contains(prompt, "--thread-id") {
		t.Error("thread 0 must not advertise --thread-id")
	}
}

func TestChatPromptWithoutBashGivesGuidanceNotCLI(t *testing.T) {
	pp := cronGrantedProfile()
	pp.DisallowedTools = []string{"Bash"}
	prompt := systemPromptFor(t, cronPromptService(observability.EntryPointTelegram, cronTestCLI), pp, 7)
	if strings.Contains(prompt, "cron add") {
		t.Error("disallowed Bash must not be offered the CLI")
	}
	if !strings.Contains(prompt, "cannot schedule") {
		t.Error("disallowed Bash must get the ask-in-chat guidance")
	}
}

func TestChatPromptInTUISessionGivesGuidanceNotCLI(t *testing.T) {
	prompt := systemPromptFor(t, cronPromptService(observability.EntryPointTUI, cronTestCLI), cronGrantedProfile(), 0)
	if strings.Contains(prompt, "cron add") {
		t.Error("TUI sessions use a synthetic chat id and must not be offered the CLI")
	}
	if !strings.Contains(prompt, "cannot schedule") {
		t.Error("TUI session must get the ask-in-chat guidance")
	}
}

func TestChatPromptWithoutWorkingDirectoryGivesGuidanceNotCLI(t *testing.T) {
	pp := &profiles.PromptProfile{CapabilityProfile: "execute_safe"}
	prompt := systemPromptFor(t, cronPromptService(observability.EntryPointTelegram, cronTestCLI), pp, 0)
	if strings.Contains(prompt, "cron add") {
		t.Error("chat mode without cwd disallows Bash and must not be offered the CLI")
	}
}

func TestChatPromptWithoutDaemonPathGivesGuidance(t *testing.T) {
	prompt := systemPromptFor(t, cronPromptService(observability.EntryPointTelegram, ""), cronGrantedProfile(), 0)
	if strings.Contains(prompt, "cron add") || !strings.Contains(prompt, "cannot schedule") {
		t.Error("unknown daemon path must give guidance and no CLI")
	}
}

func TestChatPromptOmitsCwdFlagWhenCwdHasUnsafeCharacter(t *testing.T) {
	pp := &profiles.PromptProfile{Cwd: `/work/a"b`, CapabilityProfile: "execute_safe"}
	prompt := systemPromptFor(t, cronPromptService(observability.EntryPointTelegram, cronTestCLI), pp, 0)
	if !strings.Contains(prompt, "cron add") {
		t.Fatal("CLI should still be offered without the cwd flag")
	}
	if strings.Contains(prompt, "--cwd") {
		t.Error("cwd the matcher would reject must be omitted, not quoted")
	}
}

func TestBridgeRequestGrantMatchesPromptOffer(t *testing.T) {
	granted := cronPromptService(observability.EntryPointTelegram, cronTestCLI)
	req := granted.buildBridgeRequest("oi", "system", cronGrantedProfile(), 4242, 7, 100, false)
	if req.Options.CronCLIPath != cronTestCLI {
		t.Fatalf("CronCLIPath = %q, want the daemon path when Bash is granted", req.Options.CronCLIPath)
	}

	denied := cronGrantedProfile()
	denied.DisallowedTools = []string{"Bash"}
	req = granted.buildBridgeRequest("oi", "system", denied, 4242, 7, 100, false)
	if req.Options.CronCLIPath != "" {
		t.Fatalf("CronCLIPath = %q, want no grant when Bash is disallowed", req.Options.CronCLIPath)
	}
}

func TestBridgeRequestCronCLIPathIsSerializedAsCronCLIPath(t *testing.T) {
	raw, err := json.Marshal(bridge.RequestOptions{CronCLIPath: cronTestCLI})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"cron_cli_path":"/usr/local/bin/aurelia"`) {
		t.Fatalf("request JSON = %s, want cron_cli_path", raw)
	}
}

func TestTUIBridgeRequestHasNoCronCLIGrant(t *testing.T) {
	svc := cronPromptService(observability.EntryPointTUI, cronTestCLI)
	req := svc.buildBridgeRequest("oi", "system", cronGrantedProfile(), 4242, 0, 100, false)
	if req.Options.CronCLIPath != "" {
		t.Fatalf("TUI request CronCLIPath = %q, want empty", req.Options.CronCLIPath)
	}
}