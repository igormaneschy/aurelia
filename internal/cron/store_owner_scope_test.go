package cron

import (
	"context"
	"strings"
	"testing"
)

// TestResolveJobIDScopedToOwner proves that job prefix resolution is scoped to
// the authenticated owner: it never resolves another owner's job, rejects an
// ambiguous prefix within the owner, and requires an owner.
func TestResolveJobIDScopedToOwner(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := newTestCronStore(t)

	for _, job := range []CronJob{
		{ID: "aaaa1111-owner-a", OwnerUserID: "owner-a", TargetChatID: 100, ScheduleType: "cron", CronExpr: "* * * * *", Prompt: "a", Active: true, LastStatus: "idle"},
		{ID: "aaaa2222-owner-b", OwnerUserID: "owner-b", TargetChatID: 200, ScheduleType: "cron", CronExpr: "* * * * *", Prompt: "b", Active: true, LastStatus: "idle"},
		{ID: "dup-job-one", OwnerUserID: "owner-a", TargetChatID: 100, ScheduleType: "cron", CronExpr: "* * * * *", Prompt: "dup 1", Active: true, LastStatus: "idle"},
		{ID: "dup-job-two", OwnerUserID: "owner-a", TargetChatID: 100, ScheduleType: "cron", CronExpr: "* * * * *", Prompt: "dup 2", Active: true, LastStatus: "idle"},
	} {
		if err := store.CreateJob(ctx, job); err != nil {
			t.Fatalf("CreateJob(%s) error = %v", job.ID, err)
		}
	}

	// A shared prefix resolves only within the calling owner's jobs.
	got, err := store.ResolveJobIDForOwner(ctx, "owner-a", "aaaa1111")
	if err != nil {
		t.Fatalf("ResolveJobIDForOwner(owner-a) error = %v", err)
	}
	if got != "aaaa1111-owner-a" {
		t.Fatalf("ResolveJobIDForOwner(owner-a) = %q, want %q", got, "aaaa1111-owner-a")
	}
	got, err = store.ResolveJobIDForOwner(ctx, "owner-b", "aaaa2222")
	if err != nil {
		t.Fatalf("ResolveJobIDForOwner(owner-b) error = %v", err)
	}
	if got != "aaaa2222-owner-b" {
		t.Fatalf("ResolveJobIDForOwner(owner-b) = %q, want %q", got, "aaaa2222-owner-b")
	}
	// The shared "aaaa" prefix matches exactly one job per owner.
	got, err = store.ResolveJobIDForOwner(ctx, "owner-a", "aaaa")
	if err != nil {
		t.Fatalf("ResolveJobIDForOwner(owner-a, shared prefix) error = %v", err)
	}
	if got != "aaaa1111-owner-a" {
		t.Fatalf("ResolveJobIDForOwner(owner-a, shared prefix) = %q, want %q", got, "aaaa1111-owner-a")
	}

	// A prefix that only matches another owner's job is not found, and that
	// job is left untouched.
	if got, err := store.ResolveJobIDForOwner(ctx, "owner-a", "aaaa2222"); err == nil {
		t.Fatalf("ResolveJobIDForOwner(owner-a, owner-b prefix) resolved %q, want not found", got)
	} else if !strings.Contains(err.Error(), "not found") {
		t.Fatalf("ResolveJobIDForOwner(owner-a, owner-b prefix) error = %v, want not found", err)
	}
	other, err := store.GetJob(ctx, "aaaa2222-owner-b")
	if err != nil {
		t.Fatalf("GetJob(owner-b) error = %v", err)
	}
	if other == nil || !other.Active || other.OwnerUserID != "owner-b" {
		t.Fatalf("owner-b job changed after cross-owner resolution attempt: %#v", other)
	}

	// A prefix matching two jobs of the same owner is ambiguous.
	if got, err := store.ResolveJobIDForOwner(ctx, "owner-a", "dup-job"); err == nil {
		t.Fatalf("ResolveJobIDForOwner(owner-a, ambiguous prefix) resolved %q, want ambiguous error", got)
	} else if !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("ResolveJobIDForOwner(owner-a, ambiguous prefix) error = %v, want ambiguous", err)
	}

	// Wildcard characters are rejected for a valid owner.
	for _, prefix := range []string{"aaaa%", "aaaa_"} {
		if got, err := store.ResolveJobIDForOwner(ctx, "owner-a", prefix); err == nil {
			t.Fatalf("ResolveJobIDForOwner(owner-a, %q) resolved %q, want invalid prefix error", prefix, got)
		} else if !strings.Contains(err.Error(), "invalid job id prefix") {
			t.Fatalf("ResolveJobIDForOwner(owner-a, %q) error = %v, want invalid prefix", prefix, err)
		}
	}

	// An empty owner never resolves.
	if got, err := store.ResolveJobIDForOwner(ctx, "", "aaaa1111"); err == nil {
		t.Fatalf("ResolveJobIDForOwner with empty owner resolved %q, want error", got)
	}
	if got, err := store.ResolveJobIDForOwner(ctx, "   ", "aaaa1111"); err == nil {
		t.Fatalf("ResolveJobIDForOwner with blank owner resolved %q, want error", got)
	}
}
