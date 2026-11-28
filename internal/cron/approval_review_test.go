package cron

import (
	"context"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/agents"
)

func TestApprovalReviewRequiresOwnerAndIsSingleUse(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	job := CronJob{ID: "review-job", OwnerUserID: "123", TargetChatID: 123,
		Cwd: t.TempDir(), ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "report"}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	runtime := NewBridgeCronRuntime(nil, &fakeRegistry{agents: map[string]*agents.Agent{}}, &fakePersona{prompt: "base"}, "", "", "")
	reviews := NewApprovalReviews(store, runtime, staticClock{now: time.Now()})
	review, err := reviews.Begin(ctx, job.ID, job.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}
	if err := reviews.Confirm(ctx, review.Token, "999"); err == nil {
		t.Fatal("wrong user confirmed review")
	}
	if err := reviews.Confirm(ctx, review.Token, job.OwnerUserID); err != nil {
		t.Fatal(err)
	}
	if err := reviews.Confirm(ctx, review.Token, job.OwnerUserID); err == nil {
		t.Fatal("review token replay succeeded")
	}
	if err := reviews.Revoke(ctx, job.ID, "999"); err == nil {
		t.Fatal("another user revoked approval")
	}
	if err := reviews.Revoke(ctx, job.ID, job.OwnerUserID); err != nil {
		t.Fatal(err)
	}
}

func TestApprovalReviewInvalidatedByDeleteAndRecreate(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	job := CronJob{ID: "reused-review", OwnerUserID: "123", Cwd: t.TempDir(), Prompt: "original"}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	runtime := NewBridgeCronRuntime(nil, &fakeRegistry{agents: map[string]*agents.Agent{}}, &fakePersona{prompt: "base"}, "", "", "")
	reviews := NewApprovalReviews(store, runtime, staticClock{now: time.Now()})
	review, err := reviews.Begin(ctx, job.ID, job.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteJob(ctx, job.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := reviews.Confirm(ctx, review.Token, job.OwnerUserID); err == nil {
		t.Fatal("old review confirmed a newly created job with the same ID")
	}
}

func TestApprovalReviewInvalidatedByChangeThenRevert(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	job := CronJob{ID: "review-reverted", OwnerUserID: "123", Cwd: t.TempDir(), Prompt: "original"}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	runtime := NewBridgeCronRuntime(nil, &fakeRegistry{agents: map[string]*agents.Agent{}}, &fakePersona{prompt: "base"}, "", "", "")
	reviews := NewApprovalReviews(store, runtime, staticClock{now: time.Now()})
	review, err := reviews.Begin(ctx, job.ID, job.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}
	changed := job
	changed.Prompt = "different"
	if err := store.UpdateJob(ctx, changed); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := reviews.Confirm(ctx, review.Token, job.OwnerUserID); err == nil {
		t.Fatal("confirmed a review after the job changed and reverted")
	}
}

func TestApprovalReviewInvalidatesOtherOutstandingReviews(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	job := CronJob{ID: "review-concurrent", OwnerUserID: "123", Cwd: t.TempDir(), Prompt: "original"}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	runtime := NewBridgeCronRuntime(nil, &fakeRegistry{agents: map[string]*agents.Agent{}}, &fakePersona{prompt: "base"}, "", "", "")
	reviews := NewApprovalReviews(store, runtime, staticClock{now: time.Now()})
	first, err := reviews.Begin(ctx, job.ID, job.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}
	second, err := reviews.Begin(ctx, job.ID, job.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}
	if err := reviews.Confirm(ctx, first.Token, job.OwnerUserID); err != nil {
		t.Fatal(err)
	}
	if err := reviews.Confirm(ctx, second.Token, job.OwnerUserID); err == nil {
		t.Fatal("another outstanding review confirmed after approval")
	}
}

func TestApprovalReviewRejectsChangedJobAndPolicy(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	job := CronJob{ID: "review-changed", OwnerUserID: "123", Cwd: t.TempDir(), Prompt: "report"}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	runtime := NewBridgeCronRuntime(nil, &fakeRegistry{agents: map[string]*agents.Agent{}}, &fakePersona{prompt: "base"}, "", "", "")
	reviews := NewApprovalReviews(store, runtime, staticClock{now: time.Now()})
	review, err := reviews.Begin(ctx, job.ID, job.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}
	job.Prompt = "different"
	if err := store.UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := reviews.Confirm(ctx, review.Token, job.OwnerUserID); err == nil {
		t.Fatal("confirmed changed job")
	}
	review, err = reviews.Begin(ctx, job.ID, job.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}
	runtime.defaultModel = "changed"
	if err := reviews.Confirm(ctx, review.Token, job.OwnerUserID); err == nil {
		t.Fatal("confirmed changed policy")
	}
}
