package cron

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/agents"
	"github.com/igormaneschy/aurelia/internal/bridge"
)

func TestCronRuntimeDispatchesOnlyMatchingApprovedRequest(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	due := time.Now().UTC().Add(-time.Minute)
	job := CronJob{ID: "job-runtime", OwnerUserID: "123", TargetChatID: 123,
		Cwd: t.TempDir(), ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "report", Active: true, NextRunAt: &due}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	executor := &fakeBridgeExecutor{result: &bridge.Event{Type: "result", Content: "ok"}}
	runtime := NewBridgeCronRuntime(nil, &fakeRegistry{agents: map[string]*agents.Agent{}}, &fakePersona{prompt: "base"}, "", "", "")
	runtime.execute = executor.Execute
	runtime.SetApprovalStore(store)
	if _, err := runtime.ExecuteJob(ctx, job); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("unapproved job: got %v, want approval required", err)
	}
	if executor.lastReq.Command != "" {
		t.Fatal("unapproved job reached bridge")
	}
	request, err := runtime.prepareJobRequest(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	policyHash, err := approvalRequestFingerprint(request)
	if err != nil {
		t.Fatal(err)
	}
	definitionHash, err := approvalFingerprint(job)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.saveApproval(ctx, job.ID, job.OwnerUserID, definitionHash, policyHash); err != nil {
		t.Fatal(err)
	}
	stored, err := store.GetJob(ctx, job.ID)
	if err != nil || stored == nil {
		t.Fatalf("load approved job: %v", err)
	}
	job = *stored
	if _, err := runtime.ExecuteJob(ctx, job); err != nil {
		t.Fatalf("approved job failed: %v", err)
	}
	if executor.lastReq.Command != "query" {
		t.Fatal("approved job did not reach bridge")
	}
	executor.lastReq = bridge.Request{}
	paused := job
	paused.Active = false
	if err := store.UpdateJob(ctx, paused); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.ExecuteJob(ctx, job); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("paused job: got %v, want approval required", err)
	}
	if executor.lastReq.Command != "" {
		t.Fatal("paused job reached bridge")
	}
	if err := store.UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	stored, err = store.GetJob(ctx, job.ID)
	if err != nil || stored == nil {
		t.Fatalf("load resumed job: %v", err)
	}
	job = *stored
	runtime.defaultModel = "changed-model"
	if _, err := runtime.ExecuteJob(ctx, job); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("changed request: got %v, want approval required", err)
	}
	if executor.lastReq.Command != "" {
		t.Fatal("changed request reached bridge")
	}
	jobs, err := store.ListDueJobs(ctx, time.Now().UTC(), 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 0 {
		t.Fatalf("stale policy blocks the due-job queue: %d jobs", len(jobs))
	}
}
