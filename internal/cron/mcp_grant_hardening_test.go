package cron

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/agents"
	pipelinepkg "github.com/igormaneschy/aurelia/internal/pipeline"
	"github.com/igormaneschy/aurelia/internal/security"
)

func TestToolGrantRejectsNamesThatDisplayWithServerPrefix(t *testing.T) {
	cases := map[string]string{
		"server prefix":        "notion/notion_search",
		"dashed server prefix": "my-server/my-server_list",
		"short prefix":         "notion-mcp/notion_search",
		"mcp mode prefix":      "notion/mcp__notion_search",
	}
	for name, grant := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := normalizeMCPServers([]string{grant}); err == nil {
				t.Fatalf("grant %q accepted; its tool name can equal another tool's displayed name", grant)
			}
		})
	}
}

func TestToolGrantAcceptsNamesOutsideDisplayPrefixes(t *testing.T) {
	for _, grant := range []string{"notion/search", "notion/notionsearch", "google/calendar_list_events"} {
		if _, err := normalizeMCPServers([]string{grant}); err != nil {
			t.Fatalf("grant %q rejected: %v", grant, err)
		}
	}
}

func TestToolGrantToolNameLengthIsBelowDisplayLimit(t *testing.T) {
	if _, err := normalizeMCPServers([]string{"google/" + strings.Repeat("a", 63)}); err != nil {
		t.Fatalf("63-character tool rejected: %v", err)
	}
	if _, err := normalizeMCPServers([]string{"google/" + strings.Repeat("a", 64)}); err == nil {
		t.Fatal("64-character tool accepted; it can equal a hash-truncated displayed name")
	}
}

func TestReservedObjectNamesAreRefused(t *testing.T) {
	for _, grant := range []string{"__proto__/calendar_list_events", "constructor/calendar_list_events", "toString/calendar_list_events"} {
		if _, err := normalizeMCPServers([]string{grant}); err == nil {
			t.Fatalf("reserved name in grant %q accepted", grant)
		}
	}
}

func TestToolGrantRefusesMemoryAdmin(t *testing.T) {
	withTools := CronJob{AllowMemoryAdmin: true, MCPServers: []string{"google/calendar_list_events"}}
	if _, err := normalizeJobMCPGrant(withTools); err == nil {
		t.Fatal("memory admin with a per-tool grant was accepted")
	}
	plain := CronJob{AllowMemoryAdmin: true, MCPServers: []string{"google"}}
	if _, err := normalizeJobMCPGrant(plain); err != nil {
		t.Fatalf("memory admin with a whole-server grant refused: %v", err)
	}
}

func TestCreateJobRefusesMemoryAdminWithToolGrant(t *testing.T) {
	svc := NewService(newTestCronStore(t), nil)
	_, err := svc.CreateJob(context.Background(), CronJob{
		OwnerUserID: "1", TargetChatID: 42, ScheduleType: "cron", CronExpr: "* * * * *",
		Prompt: "agenda", MCPServers: []string{"google/calendar_list_events"}, AllowMemoryAdmin: true,
	})
	if err == nil {
		t.Fatal("job with memory admin and a per-tool grant was created")
	}
}

func TestPrepareJobRequestToolGrantFinalToolsAreMCPOnly(t *testing.T) {
	configPath := writeMCPConfig(t, `{"mcpServers": {"google": {"command": "fake-google"}}}`)
	for _, profile := range []string{"execute_safe", "privileged"} {
		t.Run(profile, func(t *testing.T) {
			agent := &agents.Agent{Name: "reader", CapabilityProfile: profile}
			runtime := mcpTestRuntime(t, configPath, agent, &security.SecurityConfig{AllowPrivilegedAgents: true})
			job := CronJob{ID: "job-final", OwnerUserID: "1", TargetChatID: 2, Prompt: "agenda", AgentName: "reader",
				Cwd: t.TempDir(), MCPServers: []string{"google/calendar_list_events"}}
			req, err := runtime.prepareJobRequest(context.Background(), job)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(req.Options.AllowedTools, []string{"mcp"}) {
				t.Fatalf("final allowed tools = %v, want exactly [mcp]", req.Options.AllowedTools)
			}
			for _, web := range WebToolNames {
				if !containsToolName(req.Options.DisallowedTools, web) {
					t.Fatalf("web tool %s not denied", web)
				}
			}
		})
	}
}

// A stored tool grant that fails to decode must end with no MCP access at all, and the
// approval recorded for the good grant must stop matching the loaded job.
func TestStoredToolGrantThatFailsDecodeHasNoMCPAccess(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	svc := NewService(store, nil)
	jobID, err := svc.CreateJob(ctx, CronJob{
		OwnerUserID: "1", TargetChatID: 42, ScheduleType: "cron",
		CronExpr: "* * * * *", Prompt: "agenda", MCPServers: []string{"google/calendar_list_events"},
	})
	if err != nil {
		t.Fatal(err)
	}
	approved, err := store.GetJob(ctx, jobID)
	if err != nil || approved == nil {
		t.Fatalf("get approved job: %v", err)
	}
	approvedHash, err := approvalFingerprint(*approved)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.saveApproval(ctx, jobID, approved.OwnerUserID, approvedHash, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`UPDATE cron_jobs SET mcp_servers = ? WHERE id = ?`, `["google/calendar_list_events","google/bad name"]`, jobID); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.GetJob(ctx, jobID)
	if err != nil || loaded == nil {
		t.Fatalf("get corrupted job: %v", err)
	}
	if loaded.MCPServers != nil {
		t.Fatalf("undecodable grant loaded as %v, want no grant", loaded.MCPServers)
	}
	if hash, err := approvalFingerprint(*loaded); err != nil || hash == approvedHash {
		t.Fatalf("approval still matches the corrupted job (err=%v)", err)
	}
	configPath := writeMCPConfig(t, `{"mcpServers": {"google": {"command": "fake-google"}}}`)
	req, err := mcpTestRuntime(t, configPath, nil, nil).prepareJobRequest(ctx, *loaded)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(req.Options.AllowedTools, "mcp") || req.Options.Security.AllowedMCPServers != nil {
		t.Fatalf("corrupted grant reached the request: tools=%v servers=%v", req.Options.AllowedTools, req.Options.Security.AllowedMCPServers)
	}
}

// A plain server grant validates as it did before per-tool grants: the reserved-name refusal
// applies only to tool grants, and allowed_mcp_servers is an array, so no prototype risk.
func TestPlainGrantNamedConstructorNormalizesAsBefore(t *testing.T) {
	for _, name := range []string{"constructor", "__proto__"} {
		got, err := normalizeMCPServers([]string{name})
		if err != nil || !slices.Equal(got, []string{name}) {
			t.Fatalf("plain grant %q = %v, %v; want unchanged", name, got, err)
		}
	}
}

// The adapter's fallback treats - and _ as equal when no exact name exists, so a tool part
// that equals a display prefix up to - and _ is refused too.
func TestToolGrantRefusesHyphenUnderscoreDisplayPrefix(t *testing.T) {
	for _, grant := range []string{"notion/notion-search", "my-server/my_server_list"} {
		if _, err := normalizeMCPServers([]string{grant}); err == nil {
			t.Fatalf("grant %q accepted; the adapter fallback can resolve it to a prefixed tool", grant)
		}
	}
	if _, err := normalizeMCPServers([]string{"google/calendar_list_events"}); err != nil {
		t.Fatalf("google/calendar_list_events rejected: %v", err)
	}
}

// A tool-grant job has no Bash, so it must get neither the cron CLI text nor CronCLIPath.
// The plain-grant control proves the same agent and cwd would get both.
func TestToolGrantJobGetsNoCronCLI(t *testing.T) {
	configPath := writeMCPConfig(t, `{"mcpServers": {"google": {"command": "fake-google"}}}`)
	agent := &agents.Agent{Name: "reader", CapabilityProfile: "execute_safe"}
	cwd := t.TempDir()
	const exe = "/opt/aurelia/bin/aurelia"
	cliText := pipelinepkg.CronCLIInstructions(exe, 2, 0, 1, cwd)
	if cliText == "" {
		t.Fatal("control: CronCLIInstructions is empty for the test cwd")
	}
	runtime := mcpTestRuntime(t, configPath, agent, nil)
	runtime.SetExePath(exe)

	control, err := runtime.prepareJobRequest(context.Background(), CronJob{ID: "job-cli-plain", OwnerUserID: "1", TargetChatID: 2,
		Prompt: "agenda", AgentName: "reader", Cwd: cwd, MCPServers: []string{"google"}})
	if err != nil {
		t.Fatal(err)
	}
	if control.Options.CronCLIPath != exe || !strings.Contains(control.Options.SystemPrompt, cliText) {
		t.Fatalf("control: plain job lost the cron CLI (path=%q)", control.Options.CronCLIPath)
	}

	req, err := runtime.prepareJobRequest(context.Background(), CronJob{ID: "job-cli-tool", OwnerUserID: "1", TargetChatID: 2,
		Prompt: "agenda", AgentName: "reader", Cwd: cwd, MCPServers: []string{"google/calendar_list_events"}})
	if err != nil {
		t.Fatal(err)
	}
	if req.Options.CronCLIPath != "" {
		t.Fatalf("tool-grant job has CronCLIPath %q", req.Options.CronCLIPath)
	}
	if strings.Contains(req.Options.SystemPrompt, cliText) {
		t.Fatal("tool-grant job prompt advertises the cron CLI")
	}
}
