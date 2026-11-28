package cron

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/agents"
	"github.com/igormaneschy/aurelia/internal/bridge"
)

func TestUnapprovedOneShotDoesNotDispatchOrDisappear(t *testing.T) {
	ctx := context.Background()
	store, err := NewSQLiteCronStore(filepath.Join(t.TempDir(), "cron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	when := now.Add(-time.Minute)
	service := NewService(store, staticClock{now: now})
	jobID, err := service.CreateJob(ctx, CronJob{
		OwnerUserID: "123", TargetChatID: 123, ScheduleType: "once",
		RunAt: &when, Prompt: "Set cwd to " + t.TempDir() + ". Run: report",
	})
	if err != nil {
		t.Fatal(err)
	}
	executor := &fakeBridgeExecutor{result: &bridge.Event{Type: "result", Content: "ok"}}
	runtime := NewBridgeCronRuntime(nil, &fakeRegistry{agents: map[string]*agents.Agent{}}, &fakePersona{prompt: "base"}, "", "", "")
	runtime.execute = executor.Execute
	scheduler, err := NewScheduler(store, runtime, staticClock{now: now}, SchedulerConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scheduler.RunDueJobs(ctx); err != nil {
		t.Fatal(err)
	}
	if executor.lastReq.Command != "" {
		t.Errorf("unapproved job was dispatched: %+v", executor.lastReq)
	}
	job, err := store.GetJob(ctx, jobID)
	if err != nil {
		t.Fatal(err)
	}
	if job == nil || !job.Active || job.NextRunAt == nil {
		t.Errorf("unapproved one-shot job was lost: %+v", job)
	}
}

func TestUnapprovedAgentProfileAndExplicitCwdDoNotDispatch(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	job := CronJob{ID: "agent-profile", OwnerUserID: "123", TargetChatID: 123,
		AgentName: "exec", Cwd: t.TempDir(), ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "run"}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	executor := &fakeBridgeExecutor{result: &bridge.Event{Type: "result", Content: "ok"}}
	registry := &fakeRegistry{agents: map[string]*agents.Agent{
		"exec": {Name: "exec", Cwd: t.TempDir(), CapabilityProfile: "execute_safe", AllowedTools: []string{"Bash"}},
	}}
	runtime := NewBridgeCronRuntime(nil, registry, &fakePersona{prompt: "base"}, "", "", "")
	runtime.execute = executor.Execute
	runtime.SetApprovalStore(store)

	if _, err := runtime.ExecuteJob(ctx, job); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("unapproved agent job: got %v, want approval required", err)
	}
	if executor.lastReq.Command != "" {
		t.Fatal("unapproved agent profile or explicit cwd reached the bridge")
	}
}

func TestLegacyBackfilledJobRequiresApproval(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "cron.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		CREATE TABLE cron_jobs (
			id TEXT PRIMARY KEY,
			owner_user_id TEXT NOT NULL,
			target_chat_id INTEGER NOT NULL,
			schedule_type TEXT NOT NULL,
			cron_expr TEXT NOT NULL DEFAULT '',
			run_at DATETIME,
			prompt TEXT NOT NULL,
			active INTEGER NOT NULL DEFAULT 1,
			last_run_at DATETIME,
			next_run_at DATETIME,
			last_status TEXT NOT NULL DEFAULT 'idle',
			last_error TEXT NOT NULL DEFAULT '',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);
		INSERT INTO cron_jobs (id, owner_user_id, target_chat_id, schedule_type, cron_expr, prompt, next_run_at)
		VALUES ('legacy-approval', '123', 123, 'cron', '* * * * *',
			'Set cwd to /tmp/project. Run: report', datetime('now', '-1 hour'));
	`)
	if closeErr := db.Close(); closeErr != nil {
		t.Fatalf("db.Close() error = %v", closeErr)
	}
	if err != nil {
		t.Fatal(err)
	}

	store, err := NewSQLiteCronStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	job, err := store.GetJob(ctx, "legacy-approval")
	if err != nil || job == nil {
		t.Fatalf("legacy job unavailable: %v", err)
	}
	if job.Cwd != "/tmp/project" {
		t.Fatalf("Cwd = %q, want migrated /tmp/project", job.Cwd)
	}
	if job.ApprovalRecorded {
		t.Fatal("legacy backfill created an approval")
	}
	due, err := store.ListDueJobs(ctx, time.Now().UTC().Add(time.Hour), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 0 {
		t.Fatalf("unapproved legacy job entered the due queue: %+v", due)
	}
	claimed, err := store.claimApprovedDispatch(ctx, *job, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	if claimed {
		t.Fatal("legacy job received a dispatch claim without approval")
	}
}

func TestApprovalPersistsAcrossStoreRestart(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "cron.db")
	store, err := NewSQLiteCronStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	due := time.Now().UTC().Add(-time.Minute)
	job := CronJob{ID: "restart-approved", OwnerUserID: "123", TargetChatID: 123,
		ScheduleType: "once", RunAt: &due, NextRunAt: &due, Prompt: "report", Active: true}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	definition, err := approvalFingerprint(job)
	if err != nil {
		t.Fatal(err)
	}
	policy := strings.Repeat("b", 64)
	if err := store.saveApproval(ctx, job.ID, job.OwnerUserID, definition, policy); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := NewSQLiteCronStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })

	stored, err := reopened.GetJob(ctx, job.ID)
	if err != nil || stored == nil {
		t.Fatalf("approved job unavailable after restart: %v", err)
	}
	if !stored.ApprovalRecorded {
		t.Fatal("approval was lost across restart")
	}
	approved, err := reopened.matchesApproval(ctx, *stored, policy)
	if err != nil {
		t.Fatal(err)
	}
	if !approved {
		t.Fatal("stored approval did not verify after restart")
	}
	dueJobs, err := reopened.ListDueJobs(ctx, time.Now().UTC(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(dueJobs) != 1 || dueJobs[0].ID != job.ID {
		t.Fatalf("approved job missing from due queue after restart: %+v", dueJobs)
	}
}
