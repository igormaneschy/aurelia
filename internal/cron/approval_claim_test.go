package cron

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestCronDispatchClaimSeesRevocationAcrossStoreConnections(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "cron.db")
	first, err := NewSQLiteCronStore(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Close() })
	second, err := NewSQLiteCronStore(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = second.Close() })
	job := CronJob{ID: "cross-connection", OwnerUserID: "123", Prompt: "report", Active: true}
	if err := first.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	fingerprint, err := approvalFingerprint(job)
	if err != nil {
		t.Fatal(err)
	}
	policy := strings.Repeat("a", 64)
	if err := first.saveApproval(ctx, job.ID, job.OwnerUserID, fingerprint, policy); err != nil {
		t.Fatal(err)
	}
	current, err := second.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.revokeApproval(ctx, job.ID, job.OwnerUserID); err != nil {
		t.Fatal(err)
	}
	claimed, err := second.claimApprovedDispatch(ctx, *current, policy)
	if err != nil || claimed {
		t.Fatalf("cross-connection revocation was missed: claimed=%t err=%v", claimed, err)
	}
}

func TestCronDispatchClaimRequiresCurrentApprovalAndActiveRevision(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	job := CronJob{ID: "claim-job", OwnerUserID: "123", Prompt: "report", Active: true}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	policy := strings.Repeat("a", 64)
	fingerprint, err := approvalFingerprint(job)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.saveApproval(ctx, job.ID, job.OwnerUserID, fingerprint, policy); err != nil {
		t.Fatal(err)
	}
	current, err := store.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := store.claimApprovedDispatch(ctx, *current, policy)
	if err != nil || !claimed {
		t.Fatalf("expected approved dispatch claim: claimed=%t err=%v", claimed, err)
	}
	if err := store.revokeApproval(ctx, job.ID, job.OwnerUserID); err != nil {
		t.Fatal(err)
	}
	claimed, err = store.claimApprovedDispatch(ctx, *current, policy)
	if err != nil || claimed {
		t.Fatalf("revoked approval was claimed: claimed=%t err=%v", claimed, err)
	}
}
