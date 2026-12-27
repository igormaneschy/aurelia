package main

import (
	"bytes"
	"context"
	"database/sql"
	"log"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/agents"
	"github.com/igormaneschy/aurelia/internal/cron"
	_ "modernc.org/sqlite"
)

// scheduledAgentWithCwd loads one scheduled agent whose frontmatter cwd is raw.
func scheduledAgentWithCwd(t *testing.T, name, raw string) *agents.Registry {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "agents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: " + name + "\nschedule: \"0 9 * * *\"\ncwd: \"" + raw + "\"\ncapability_profile: read_only\n---\nDaily report\n"
	if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	reg, err := agents.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func newScheduledTestStore(t *testing.T) (*cron.SQLiteCronStore, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cron.db")
	store, err := cron.NewSQLiteCronStore(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store, path
}

func TestScheduledAgentCwdIsResolvedForNewAgents(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	relAbs, err := filepath.Abs("relative/proj")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ name, raw, want string }{
		{"home", "~/proj", filepath.Join(home, "proj")},
		{"relative", "relative/proj", relAbs},
		{"absolute", "/tmp", "/tmp"},
		{"empty", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store, _ := newScheduledTestStore(t)
			agent := "agent-" + tc.name
			registerScheduledAgents(store, scheduledAgentWithCwd(t, agent, tc.raw), 42)
			job, err := store.GetJob(ctx, "scheduled-agent-"+agent)
			if err != nil || job == nil {
				t.Fatalf("agent with cwd %q was not registered: %v", tc.raw, err)
			}
			if job.Cwd != tc.want {
				t.Fatalf("cwd = %q, want %q", job.Cwd, tc.want)
			}
		})
	}
}

func TestScheduledAgentUnacceptableCwdIsLoggedWithAgentName(t *testing.T) {
	ctx := context.Background()
	store, _ := newScheduledTestStore(t)
	var logs bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(prev) })

	registerScheduledAgents(store, scheduledAgentWithCwd(t, "bad-cwd", `/work/a\x01b`), 42)

	if job, _ := store.GetJob(ctx, "scheduled-agent-bad-cwd"); job != nil {
		t.Fatalf("registered a job with a control character in its cwd: %+v", job)
	}
	if !bytes.Contains(logs.Bytes(), []byte(`"bad-cwd"`)) {
		t.Fatalf("log does not name the agent:\n%s", logs.String())
	}
}

func TestScheduledAgentStartupQueuesNoApprovalOrCard(t *testing.T) {
	ctx := context.Background()
	store, _ := newScheduledTestStore(t)
	registerScheduledAgents(store, scheduledAgentWithCwd(t, "daily", "~/proj"), 42)

	job, err := store.GetJob(ctx, "scheduled-agent-daily")
	if err != nil || job == nil {
		t.Fatalf("scheduled agent job unavailable: %v", err)
	}
	if job.ApprovalRecorded {
		t.Fatal("startup registration recorded an approval")
	}
	cards, err := store.ListDueActivationCards(ctx, time.Now().Add(400*24*time.Hour), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 0 {
		t.Fatalf("startup registration queued %d activation cards, want 0", len(cards))
	}
}

// An approved job stored with a legacy cwd keeps its definition and approval
// when the same agent file is synced again.
func TestScheduledAgentExistingApprovedJobIsNotChanged(t *testing.T) {
	ctx := context.Background()
	store, dbPath := newScheduledTestStore(t)
	reg := scheduledAgentWithCwd(t, "legacy", "~/proj")
	agent := reg.Scheduled()[0]
	if err := store.CreateJob(ctx, cron.CronJob{
		ID: "scheduled-agent-legacy", OwnerUserID: "42", AgentName: agent.Name, Cwd: "~/proj",
		ScheduleType: "cron", CronExpr: agent.Schedule, Prompt: agent.Prompt, Active: true,
	}); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(ctx, `INSERT INTO cron_job_approvals
		(job_id, owner_user_id, definition_hash, policy_hash) VALUES (?, ?, ?, ?)`,
		"scheduled-agent-legacy", "42", "def", "policy"); err != nil {
		t.Fatal(err)
	}

	registerScheduledAgents(store, reg, 42)

	job, err := store.GetJob(ctx, "scheduled-agent-legacy")
	if err != nil || job == nil {
		t.Fatalf("job unavailable after re-sync: %v", err)
	}
	if job.Cwd != "~/proj" {
		t.Fatalf("re-sync changed the stored cwd to %q, want the legacy %q", job.Cwd, "~/proj")
	}
	if !job.ApprovalRecorded {
		t.Fatal("re-sync of an unchanged agent dropped its approval")
	}
}
