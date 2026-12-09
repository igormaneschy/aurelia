package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/agents"
	"github.com/igormaneschy/aurelia/internal/cron"
)

func scheduledAgentRegistry(t *testing.T) *agents.Registry {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "agents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := `---
name: daily-report
schedule: "0 9 * * *"
cwd: /tmp
capability_profile: read_only
---
Daily report
`
	if err := os.WriteFile(filepath.Join(dir, "daily-report.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	reg, err := agents.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func TestRegisterScheduledAgentsBindsOwnerAndLeavesJobPending(t *testing.T) {
	ctx := context.Background()
	store, err := cron.NewSQLiteCronStore(filepath.Join(t.TempDir(), "cron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	registerScheduledAgents(store, scheduledAgentRegistry(t), 42)

	job, err := store.GetJob(ctx, "scheduled-agent-daily-report")
	if err != nil || job == nil {
		t.Fatalf("scheduled agent job unavailable: %v", err)
	}
	if job.OwnerUserID != "42" {
		t.Fatalf("owner = %q, want the configured default owner so review is possible", job.OwnerUserID)
	}
	if job.ApprovalRecorded {
		t.Fatal("startup registration created an approval")
	}
	due, err := store.ListDueJobs(ctx, time.Now().UTC().Add(7*24*time.Hour), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 0 {
		t.Fatalf("unapproved scheduled agent entered the due queue: %+v", due)
	}
}

func TestRegisterScheduledAgentsWithoutOwnerSkipsRegistration(t *testing.T) {
	ctx := context.Background()
	store, err := cron.NewSQLiteCronStore(filepath.Join(t.TempDir(), "cron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	registerScheduledAgents(store, scheduledAgentRegistry(t), 0)

	job, err := store.GetJob(ctx, "scheduled-agent-daily-report")
	if err != nil {
		t.Fatal(err)
	}
	if job != nil {
		t.Fatalf("registered an unapprovable scheduled agent job: %+v", job)
	}
}

func TestRegisterScheduledAgentsCarriesMCPGrant(t *testing.T) {
	ctx := context.Background()
	store, err := cron.NewSQLiteCronStore(filepath.Join(t.TempDir(), "cron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	dir := filepath.Join(t.TempDir(), "agents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := `---
name: notebook-report
schedule: "0 9 * * *"
cwd: /tmp
capability_profile: read_only
mcp_servers:
  notebooklm: {}
  vault: {}
---
Daily notebook report
`
	if err := os.WriteFile(filepath.Join(dir, "notebook-report.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	reg, err := agents.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	registerScheduledAgents(store, reg, 42)

	job, err := store.GetJob(ctx, "scheduled-agent-notebook-report")
	if err != nil || job == nil {
		t.Fatalf("scheduled agent job unavailable: %v", err)
	}
	want := []string{"notebooklm", "vault"}
	if len(job.MCPServers) != len(want) {
		t.Fatalf("MCP servers = %v, want %v", job.MCPServers, want)
	}
	for i := range want {
		if job.MCPServers[i] != want[i] {
			t.Fatalf("MCP servers = %v, want %v", job.MCPServers, want)
		}
	}
	if job.AllowMemoryAdmin {
		t.Fatal("scheduled agent inherited memory admin without an explicit opt-in")
	}
}
