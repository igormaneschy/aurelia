package cron

import (
	"context"
	"strings"
	"testing"
)

func TestDeletingJobRemovesApprovalBeforeIDReuse(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	job := CronJob{ID: "reused-id", OwnerUserID: "123", Prompt: "report", Active: true}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	hash, err := approvalFingerprint(job)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.saveApproval(ctx, job.ID, job.OwnerUserID, hash, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteJob(ctx, job.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	current, err := store.GetJob(ctx, job.ID)
	if err != nil || current == nil {
		t.Fatalf("load recreated job: %v", err)
	}
	if current.ApprovalRecorded {
		t.Fatal("recreated job inherited an approval from the deleted job")
	}
}
