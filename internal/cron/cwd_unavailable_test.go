package cron

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/security"
)

// useRealCwdCheck switches a fixture from the scripted checker to validateCronCwd.
func useRealCwdCheck(f *approvedCwdFixture) {
	f.runtime.checkCwd = validateCronCwd
}

// setAside makes dir unavailable by renaming it next to itself. Nothing is
// deleted; the returned function renames it back.
func setAside(t *testing.T, dir string) (restore func()) {
	t.Helper()
	aside := dir + ".unavailable"
	if err := os.Rename(dir, aside); err != nil {
		t.Fatalf("rename approved cwd aside: %v", err)
	}
	return func() {
		if err := os.Rename(aside, dir); err != nil {
			t.Fatalf("restore approved cwd: %v", err)
		}
	}
}

// assertRevokedOccurrence checks a definitive failure: grant revoked, nothing
// dispatched or claimed, and the occurrence still pending at its original time.
func assertRevokedOccurrence(t *testing.T, f *approvedCwdFixture, wantNext time.Time) {
	t.Helper()
	if f.grantRows(t) != 0 {
		t.Fatal("definitive failure kept the grant")
	}
	if f.executor.lastReq.Command != "" {
		t.Fatal("definitive failure reached the bridge")
	}
	if f.claimRows(t) != 0 {
		t.Fatal("definitive failure recorded a dispatch claim")
	}
	current := f.reload(t, f.job.ID)
	if !current.Active || current.NextRunAt == nil || !current.NextRunAt.Equal(wantNext) || current.LastRunAt != nil {
		t.Fatalf("definitive failure changed the occurrence: active=%v next=%v last=%v", current.Active, current.NextRunAt, current.LastRunAt)
	}
	if len(f.executionRows(t)) != 0 {
		t.Fatal("definitive failure left an execution row")
	}
}

func TestRenamedApprovedOneOffRevokesAndKeepsOccurrence(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	runAt := now.Add(-time.Minute)
	f := newApprovedCwdFixture(t, CronJob{ID: "job-renamed-oneoff", ScheduleType: "once", RunAt: &runAt, NextRunAt: &runAt, Prompt: "report", Cwd: t.TempDir()}, nil)
	useRealCwdCheck(f)
	scheduler := newTestScheduler(t, f, now)

	restore := setAside(t, f.job.Cwd)
	if _, err := scheduler.RunDueJobs(ctx); err != nil {
		t.Fatalf("RunDueJobs() error = %v", err)
	}
	assertRevokedOccurrence(t, f, runAt)
	restore()

	if _, err := scheduler.RunDueJobs(ctx); err != nil {
		t.Fatalf("RunDueJobs() after restore error = %v", err)
	}
	assertRevokedOccurrence(t, f, runAt)
}

func TestRenamedApprovedRecurringRevokesAndKeepsNextRun(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	due := now.Add(-time.Minute)
	f := newApprovedCwdFixture(t, CronJob{ID: "job-renamed-recurring", ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "report", Cwd: t.TempDir(), NextRunAt: &due}, nil)
	useRealCwdCheck(f)
	scheduler := newTestScheduler(t, f, now)

	restore := setAside(t, f.job.Cwd)
	defer restore()
	if _, err := scheduler.RunDueJobs(ctx); err != nil {
		t.Fatalf("RunDueJobs() error = %v", err)
	}
	assertRevokedOccurrence(t, f, due)
}

// assertNoDispatchNoClaim checks a retry that must not dispatch: no bridge
// request and no claim row, whatever happened to the grant.
func assertNoDispatchNoClaim(t *testing.T, f *approvedCwdFixture) {
	t.Helper()
	if f.executor.lastReq.Command != "" {
		t.Fatalf("retry reached the bridge with %+v", f.executor.lastReq)
	}
	if f.claimRows(t) != 0 {
		t.Fatal("retry recorded a dispatch claim")
	}
}

func TestTransientRetryAfterUnchangedDefinitionRunsOnceWithOneClaim(t *testing.T) {
	ctx := context.Background()
	due := time.Now().UTC().Add(-time.Minute)
	f := newApprovedCwdFixture(t, CronJob{ID: "job-retry-ok", ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "report", Cwd: t.TempDir(), NextRunAt: &due}, nil)
	f.checker.err = transientCwdErr(f.job.Cwd)
	f.checker.calls = 0
	if _, err := f.runtime.ExecuteJob(ctx, f.job); err == nil {
		t.Fatal("transient attempt unexpectedly succeeded")
	}
	useRealCwdCheck(f)

	if _, err := f.runtime.ExecuteJob(ctx, f.reload(t, f.job.ID)); err != nil {
		t.Fatalf("retry with unchanged definition: %v", err)
	}
	if f.executor.lastReq.Command != "query" || f.claimRows(t) != 1 || f.grantRows(t) != 1 {
		t.Fatalf("retry: command=%q claims=%d grants=%d", f.executor.lastReq.Command, f.claimRows(t), f.grantRows(t))
	}
}

func TestTransientThenRenamedCwdRevokesOnRetry(t *testing.T) {
	ctx := context.Background()
	due := time.Now().UTC().Add(-time.Minute)
	f := newApprovedCwdFixture(t, CronJob{ID: "job-transient-then-renamed", ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "report", Cwd: t.TempDir(), NextRunAt: &due}, nil)
	f.checker.err = transientCwdErr(f.job.Cwd)
	f.checker.calls = 0
	if _, err := f.runtime.ExecuteJob(ctx, f.job); err == nil {
		t.Fatal("transient attempt unexpectedly succeeded")
	}
	assertTransientOutcome(t, f, due)

	useRealCwdCheck(f)
	restore := setAside(t, f.job.Cwd)
	defer restore()
	if _, err := f.runtime.ExecuteJob(ctx, f.reload(t, f.job.ID)); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("retry with renamed cwd: got %v, want approval required", err)
	}
	assertRevokedOccurrence(t, f, due)
}

func TestTransientRetryRevalidatesChangedPolicyWithoutBridgeOrClaim(t *testing.T) {
	ctx := context.Background()
	due := time.Now().UTC().Add(-time.Minute)
	f := newApprovedCwdFixture(t, CronJob{ID: "job-transient-policy", ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "report", Cwd: t.TempDir(), NextRunAt: &due}, nil)
	f.checker.err = transientCwdErr(f.job.Cwd)
	f.checker.calls = 0
	if _, err := f.runtime.ExecuteJob(ctx, f.job); err == nil {
		t.Fatal("transient attempt unexpectedly succeeded")
	}
	assertTransientOutcome(t, f, due)

	useRealCwdCheck(f)
	cfg := security.DefaultConfig()
	if cfg.Mode == "block" {
		cfg.Mode = "warn"
	} else {
		cfg.Mode = "block"
	}
	f.runtime.SetSecurityConfig(&cfg)
	if _, err := f.runtime.ExecuteJob(ctx, f.reload(t, f.job.ID)); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("retry with changed policy: got %v, want approval required", err)
	}
	assertNoDispatchNoClaim(t, f)
	if f.grantRows(t) != 0 {
		t.Fatal("changed policy kept the outdated grant")
	}
}

func TestTransientRetryRevalidatesChangedDefinitionWithoutBridgeOrClaim(t *testing.T) {
	ctx := context.Background()
	due := time.Now().UTC().Add(-time.Minute)
	f := newApprovedCwdFixture(t, CronJob{ID: "job-transient-definition", ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "report", Cwd: t.TempDir(), NextRunAt: &due}, nil)
	f.checker.err = transientCwdErr(f.job.Cwd)
	f.checker.calls = 0
	if _, err := f.runtime.ExecuteJob(ctx, f.job); err == nil {
		t.Fatal("transient attempt unexpectedly succeeded")
	}
	assertTransientOutcome(t, f, due)

	useRealCwdCheck(f)
	changed := f.reload(t, f.job.ID)
	changed.Prompt = "report, revised"
	if err := f.store.UpdateJob(ctx, changed); err != nil {
		t.Fatalf("UpdateJob() error = %v", err)
	}
	if _, err := f.runtime.ExecuteJob(ctx, f.reload(t, f.job.ID)); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("retry with changed definition: got %v, want approval required", err)
	}
	assertNoDispatchNoClaim(t, f)
	if f.grantRows(t) != 0 {
		t.Fatal("changed definition kept the outdated grant")
	}
}

func TestReviewBeginAndConfirmFailClosedForUnavailableCwd(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	dir := t.TempDir()
	job := CronJob{ID: "job-review-cwd", OwnerUserID: "123", TargetChatID: 123, Cwd: dir, ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "report", Active: true}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	runtime := newTestCronRuntime()
	runtime.SetApprovalStore(store)
	reviews := NewApprovalReviews(store, runtime, staticClock{now: time.Now().UTC()})

	restore := setAside(t, dir)
	if _, err := reviews.Begin(ctx, job.ID, "123"); err == nil {
		t.Fatal("Begin accepted a job whose cwd is unavailable")
	}
	restore()

	review, err := reviews.Begin(ctx, job.ID, "123")
	if err != nil {
		t.Fatalf("Begin() with available cwd: %v", err)
	}
	restore = setAside(t, dir)
	if err := reviews.Confirm(ctx, review.Token, "123"); err == nil {
		t.Fatal("Confirm approved a job whose cwd became unavailable")
	}
	restore()

	var grants int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM cron_job_approvals WHERE job_id = ?`, job.ID).Scan(&grants); err != nil {
		t.Fatal(err)
	}
	if grants != 0 {
		t.Fatalf("unavailable cwd produced %d grants, want 0", grants)
	}
}
