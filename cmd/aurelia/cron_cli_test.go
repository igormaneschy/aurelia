package main

import (
	"context"
	"testing"

	"github.com/igormaneschy/aurelia/internal/cron"
	"github.com/igormaneschy/aurelia/internal/runtime"
)

func TestRunCronCLI_BootstrapsInstanceDirectory(t *testing.T) {
	t.Setenv("AURELIA_HOME", t.TempDir())

	if err := runCronCLI([]string{"list"}); err != nil {
		t.Fatalf("cron list with fresh AURELIA_HOME: %v", err)
	}
}

func TestRunCronCLI_AddRequiresAnOwner(t *testing.T) {
	t.Setenv("AURELIA_HOME", t.TempDir())

	if err := runCronCLI([]string{"add", "0 9 * * *", "report"}); err == nil {
		t.Fatal("created a cron job without an owner, so it could never be reviewed")
	}
}

func TestRunCronCLI_CannotApproveJobs(t *testing.T) {
	t.Setenv("AURELIA_HOME", t.TempDir())

	if err := runCronCLI([]string{"add", "0 9 * * *", "report", "--chat-id", "7", "--owner-user-id", "42"}); err != nil {
		t.Fatalf("cron add: %v", err)
	}
	resolver, err := runtime.New()
	if err != nil {
		t.Fatal(err)
	}
	store, err := cron.NewSQLiteCronStore(resolver.DBPath("cron.db"))
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := store.ListJobsByOwner(context.Background(), "42")
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("jobs = %d, want 1", len(jobs))
	}
	if jobs[0].ApprovalRecorded {
		t.Fatal("new CLI job started approved")
	}
	jobID := jobs[0].ID
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	if err := runCronCLI([]string{"approve", jobID}); err != nil {
		t.Fatalf("unknown CLI command: %v", err)
	}

	reopened, err := cron.NewSQLiteCronStore(resolver.DBPath("cron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	stored, err := reopened.GetJob(context.Background(), jobID)
	if err != nil || stored == nil {
		t.Fatalf("job unavailable: %v", err)
	}
	if stored.ApprovalRecorded {
		t.Fatal("CLI command approved a job")
	}
}
