package cron

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestCronApprovalRequiresMatchingOwnerAndReviewedDefinition(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	when := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	job := CronJob{ID: "job-approval", OwnerUserID: "123", TargetChatID: 123,
		ScheduleType: "once", RunAt: &when, Prompt: "create report", Active: true}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	fingerprint, err := approvalFingerprint(job)
	if err != nil {
		t.Fatal(err)
	}
	policy := strings.Repeat("a", 64)
	if err := store.saveApproval(ctx, job.ID, "999", fingerprint, policy); err == nil {
		t.Fatal("another user approved the job")
	}
	if err := store.saveApproval(ctx, job.ID, job.OwnerUserID, strings.Repeat("b", 64), policy); err == nil {
		t.Fatal("stale definition was approved")
	}
	if err := store.saveApproval(ctx, job.ID, job.OwnerUserID, fingerprint, policy); err != nil {
		t.Fatal(err)
	}
	storedJob, err := store.GetJob(ctx, job.ID)
	if err != nil || storedJob == nil {
		t.Fatalf("load approved job: %v", err)
	}
	job = *storedJob
	approved, err := store.matchesApproval(ctx, job, policy)
	if err != nil || !approved {
		t.Fatalf("expected matching approval: approved=%t err=%v", approved, err)
	}
	bookkeeping := job
	bookkeeping.LastStatus = "success"
	if err := store.UpdateJob(ctx, bookkeeping); err != nil {
		t.Fatal(err)
	}
	approved, err = store.matchesApproval(ctx, job, policy)
	if err != nil || !approved {
		t.Fatalf("bookkeeping invalidated approval: approved=%t err=%v", approved, err)
	}
	changed := job
	changed.Prompt = "send a different report"
	if err := store.UpdateJob(ctx, changed); err != nil {
		t.Fatal(err)
	}
	approved, err = store.matchesApproval(ctx, job, policy)
	if err != nil || approved {
		t.Fatalf("stale job snapshot still approved: approved=%t err=%v", approved, err)
	}
	if err := store.UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	approved, err = store.matchesApproval(ctx, job, policy)
	if err != nil || approved {
		t.Fatalf("reverted definition reused approval: approved=%t err=%v", approved, err)
	}
}

func TestCronApprovalRejectsMissingAndChangedPolicy(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	job := CronJob{ID: "job-policy", OwnerUserID: "123", Prompt: "report", Active: true}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	fingerprint, err := approvalFingerprint(job)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.saveApproval(ctx, job.ID, job.OwnerUserID, fingerprint, ""); err == nil {
		t.Fatal("missing policy fingerprint accepted")
	}
	policy := strings.Repeat("a", 64)
	if err := store.saveApproval(ctx, job.ID, job.OwnerUserID, fingerprint, policy); err != nil {
		t.Fatal(err)
	}
	approved, err := store.matchesApproval(ctx, job, strings.Repeat("b", 64))
	if err != nil || approved {
		t.Fatalf("changed policy still approved: approved=%t err=%v", approved, err)
	}
	if err := store.revokeApproval(ctx, job.ID, job.OwnerUserID); err != nil {
		t.Fatal(err)
	}
	approved, err = store.matchesApproval(ctx, job, policy)
	if err != nil || approved {
		t.Fatalf("revoked approval still valid: approved=%t err=%v", approved, err)
	}
}
