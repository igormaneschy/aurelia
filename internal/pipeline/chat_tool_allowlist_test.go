package pipeline

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/config"
	"github.com/igormaneschy/aurelia/internal/profiles"
	"github.com/igormaneschy/aurelia/internal/session"
)

// chatAllowlistFixture is read by bridge/chat-tool-allowlists.test.ts. AURELIA_WRITE_CHAT_GOLDEN=1
// regenerates it from buildBridgeRequest.
const chatAllowlistFixture = "../../bridge/testdata/chat-allowlists.json"

type chatAllowlistCase struct {
	Name            string   `json:"name"`
	AllowedTools    []string `json:"allowed_tools,omitempty"`
	DisallowedTools []string `json:"disallowed_tools,omitempty"`
	Profile         string   `json:"profile"`
	SecurityEnabled bool     `json:"security_enabled"`
}

// buildChatAllowlistCases builds each chat turn through the real buildBridgeRequest.
func buildChatAllowlistCases(t *testing.T) []chatAllowlistCase {
	t.Helper()
	readerCwd := t.TempDir()
	observerCwd := t.TempDir()
	cases := []struct {
		name    string
		botCwd  string
		profile *profiles.PromptProfile
		wantCwd string
	}{
		{"no profile, bot root set", "/tmp/aurelia-daemon", nil, ""},
		{"no profile, bot root empty", "", nil, ""},
		{"no profile, with cwd", "/tmp/aurelia-daemon", &profiles.PromptProfile{Name: "reader", Cwd: readerCwd}, readerCwd},
		{"observe, bot root set", "/tmp/aurelia-daemon", &profiles.PromptProfile{Name: "observer", CapabilityProfile: "observe"}, ""},
		{"observe, with cwd", "/tmp/aurelia-daemon", &profiles.PromptProfile{Name: "observer", CapabilityProfile: "observe", Cwd: observerCwd}, observerCwd},
	}
	out := make([]chatAllowlistCase, 0, len(cases))
	for _, c := range cases {
		svc := &Service{config: &config.AppConfig{}, sessions: session.NewStore(), botCwd: c.botCwd}
		req := svc.buildBridgeRequest("oi", "system", c.profile, 42, 0, 0, false)
		if c.wantCwd != "" && req.Options.Cwd != c.wantCwd {
			t.Fatalf("%s: effective cwd = %q, want %q; the case does not test a linked project", c.name, req.Options.Cwd, c.wantCwd)
		}
		if req.Options.Security == nil {
			t.Fatalf("%s: chat request without a security context", c.name)
		}
		out = append(out, chatAllowlistCase{
			Name: c.name, AllowedTools: req.Options.AllowedTools, DisallowedTools: req.Options.DisallowedTools,
			Profile: req.Options.Security.Profile, SecurityEnabled: req.Options.Security.Enabled,
		})
	}
	return out
}

func TestChatToolAllowlistsMatchFixture(t *testing.T) {
	cases := buildChatAllowlistCases(t)
	if os.Getenv("AURELIA_WRITE_CHAT_GOLDEN") != "" {
		data, err := json.MarshalIndent(cases, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(chatAllowlistFixture), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(chatAllowlistFixture, append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(chatAllowlistFixture)
	if err != nil {
		t.Fatal(err)
	}
	var want []chatAllowlistCase
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cases, want) {
		t.Fatalf("chat allowlists drifted from %s; regenerate with AURELIA_WRITE_CHAT_GOLDEN=1 after reviewing:\n%+v", chatAllowlistFixture, cases)
	}
}

// An ordinary chat must never get an empty allowlist: the bridge would then send the SDK no tools,
// and mail or calendar MCP calls would stop working.
func TestOrdinaryChatGetsToolsAndObserveGetsNone(t *testing.T) {
	for _, c := range buildChatAllowlistCases(t) {
		observe := strings.HasPrefix(c.Name, "observe")
		if observe && len(c.AllowedTools) != 0 {
			t.Errorf("%s: observe chat got tools %v", c.Name, c.AllowedTools)
		}
		if !observe && len(c.AllowedTools) == 0 {
			t.Errorf("%s: ordinary chat got an empty allowlist", c.Name)
		}
	}
}
