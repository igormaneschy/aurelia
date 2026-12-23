package cron

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestApprovalReviewsRejectOneShotAtRunAt(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	runAt := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	// One second before RunAt the one-shot is still approvable.
	early := CronJob{ID: "review-early", OwnerUserID: "1", TargetChatID: 1,
		ScheduleType: "once", RunAt: &runAt, NextRunAt: &runAt, Prompt: "report", Active: true}
	if err := store.CreateJob(ctx, early); err != nil {
		t.Fatal(err)
	}
	earlyReviews := NewApprovalReviews(store, newTestCronRuntime(), staticClock{now: runAt.Add(-time.Second)})
	review, err := earlyReviews.Begin(ctx, early.ID, early.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}
	if err := earlyReviews.Confirm(ctx, review.Token, early.OwnerUserID); err != nil {
		t.Fatalf("approval one second before run time rejected: %v", err)
	}
	storedEarly, err := store.GetJob(ctx, early.ID)
	if err != nil || storedEarly == nil {
		t.Fatalf("job unavailable: %v", err)
	}
	if !storedEarly.ApprovalRecorded {
		t.Fatal("approval recorded before run time was not stored")
	}

	// At RunAt the confirmation is rejected with the sentinel, for every
	// approval surface including private review.
	late := CronJob{ID: "review-late", OwnerUserID: "1", TargetChatID: 1,
		ScheduleType: "once", RunAt: &runAt, NextRunAt: &runAt, Prompt: "report", Active: true}
	if err := store.CreateJob(ctx, late); err != nil {
		t.Fatal(err)
	}
	lateReviews := NewApprovalReviews(store, newTestCronRuntime(), staticClock{now: runAt})
	review, err = lateReviews.Begin(ctx, late.ID, late.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}
	err = lateReviews.Confirm(ctx, review.Token, late.OwnerUserID)
	if !errors.Is(err, ErrOneShotRunAtReached) {
		t.Fatalf("confirm at run time err = %v, want %v", err, ErrOneShotRunAtReached)
	}
	storedLate, err := store.GetJob(ctx, late.ID)
	if err != nil || storedLate == nil {
		t.Fatalf("job unavailable: %v", err)
	}
	if storedLate.ApprovalRecorded {
		t.Fatal("rejected approval was stored")
	}
}

func TestApprovalRejectsExpiredOneShot(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	runAt := time.Now().UTC().Add(time.Hour)
	job := CronJob{ID: "once-expiry", OwnerUserID: "1", TargetChatID: 1,
		ScheduleType: "once", RunAt: &runAt, NextRunAt: &runAt, Prompt: "report", Active: true}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	definitionHash, err := approvalFingerprint(job)
	if err != nil {
		t.Fatal(err)
	}
	policy := strings.Repeat("a", 64)
	revision, err := store.reviewRevision(ctx, job.ID, job.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}

	// Before RunAt the one-shot is approvable.
	if err := store.saveApprovalAtRevision(ctx, job.ID, job.OwnerUserID, definitionHash, policy, revision, runAt.Add(-time.Second)); err != nil {
		t.Fatalf("approval before run time rejected: %v", err)
	}
	// At and after RunAt it is rejected with the distinguishable sentinel.
	for _, now := range []time.Time{runAt, runAt.Add(time.Second), runAt.Add(48 * time.Hour)} {
		err := store.saveApprovalAtRevision(ctx, job.ID, job.OwnerUserID, definitionHash, policy, revision, now)
		if !errors.Is(err, ErrOneShotRunAtReached) {
			t.Fatalf("approval at/after run time err = %v, want %v", err, ErrOneShotRunAtReached)
		}
	}

	// Recurring jobs are unaffected by the expiry rule.
	recurring := testActivationJob("recurring-expiry")
	if err := store.CreateJob(ctx, recurring); err != nil {
		t.Fatal(err)
	}
	recurringHash, err := approvalFingerprint(recurring)
	if err != nil {
		t.Fatal(err)
	}
	recurringRevision, err := store.reviewRevision(ctx, recurring.ID, recurring.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}
	future := time.Now().UTC().Add(100 * 365 * 24 * time.Hour)
	if err := store.saveApprovalAtRevision(ctx, recurring.ID, recurring.OwnerUserID, recurringHash, policy, recurringRevision, future); err != nil {
		t.Fatalf("recurring approval rejected: %v", err)
	}
}

func TestReviewDigestMirrorsBeginWithoutSideEffects(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	job := testActivationJob("digest-job")
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	reviews := newTestApprovalReviews(t, store)

	first, err := reviews.Begin(ctx, job.ID, job.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}
	second, err := reviews.Begin(ctx, job.ID, job.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}
	if first.Digest != second.Digest {
		t.Fatal("digest changed between reviews of an unchanged job")
	}
	if first.Token == "" || first.Token == second.Token {
		t.Fatal("review tokens were not allocated independently")
	}
	if len(first.Digest) != 16 {
		t.Fatalf("digest length = %d, want 16 hex characters", len(first.Digest))
	}

	rendered, err := reviews.ReviewDigest(ctx, job.ID, job.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}
	if rendered.Digest != first.Digest {
		t.Fatal("ReviewDigest disagrees with Begin's digest")
	}
	if rendered.Token != "" {
		t.Fatal("ReviewDigest allocated a token")
	}
	if !rendered.ExpiresAt.IsZero() {
		t.Fatal("ReviewDigest set an expiry without a token")
	}
	reviews.mu.Lock()
	pendingCount := len(reviews.pending)
	reviews.mu.Unlock()
	if pendingCount != 2 {
		t.Fatalf("pending reviews = %d, want 2 (the two Begins only)", pendingCount)
	}
}

func TestReviewDigestAndConfirmTrackCurrentDefinition(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	job := testActivationJob("digest-tracked")
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	reviews := newTestApprovalReviews(t, store)

	baseline, err := reviews.ReviewDigest(ctx, job.ID, job.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}

	// A definition change moves the digest.
	changed := job
	changed.Prompt = "different"
	if err := store.UpdateJob(ctx, changed); err != nil {
		t.Fatal(err)
	}
	afterDefinition, err := reviews.ReviewDigest(ctx, job.ID, job.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}
	if afterDefinition.Digest == baseline.Digest {
		t.Fatal("digest survived a definition change")
	}

	// A permission change moves the digest too.
	permissioned := changed
	permissioned.AllowMemoryAdmin = true
	if err := store.UpdateJob(ctx, permissioned); err != nil {
		t.Fatal(err)
	}
	afterPermission, err := reviews.ReviewDigest(ctx, job.ID, job.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}
	if afterPermission.Digest == afterDefinition.Digest {
		t.Fatal("digest survived a permission change")
	}

	// A change between Begin and Confirm is rejected by Confirm.
	pending, err := reviews.Begin(ctx, job.ID, job.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}
	moved := permissioned
	moved.Prompt = "moved again"
	if err := store.UpdateJob(ctx, moved); err != nil {
		t.Fatal(err)
	}
	if err := reviews.Confirm(ctx, pending.Token, job.OwnerUserID); err == nil {
		t.Fatal("confirmed a review after the job changed between Begin and Confirm")
	}
}
