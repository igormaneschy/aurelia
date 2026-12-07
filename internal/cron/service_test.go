package cron

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func newTestCronService(t *testing.T) *Service {
	t.Helper()

	store, err := NewSQLiteCronStore(filepath.Join(t.TempDir(), "service.db"))
	if err != nil {
		t.Fatalf("NewSQLiteCronStore() error = %v", err)
	}
	t.Cleanup(func() {
		_ = store.Close()
	})

	return NewService(store, staticClock{now: time.Date(2026, 3, 12, 10, 0, 0, 0, time.UTC)})
}

func TestService_CreateJob_ComputesNextRunForRecurring(t *testing.T) {
	t.Parallel()

	service := newTestCronService(t)

	jobID, err := service.CreateJob(context.Background(), CronJob{
		OwnerUserID:  "user-1",
		TargetChatID: 100,
		ScheduleType: "cron",
		CronExpr:     "*/5 * * * *",
		Prompt:       "Resumo diario",
		Active:       true,
	})
	if err != nil {
		t.Fatalf("CreateJob() error = %v", err)
	}
	if jobID == "" {
		t.Fatalf("expected non-empty job id")
	}

	job, err := service.store.GetJob(context.Background(), jobID)
	if err != nil {
		t.Fatalf("GetJob() error = %v", err)
	}
	if job.NextRunAt == nil {
		t.Fatalf("expected computed next run")
	}
}

func TestService_CreateJob_InferCwdFromPrompt(t *testing.T) {
	t.Parallel()

	service := newTestCronService(t)

	jobID, err := service.CreateJob(context.Background(), CronJob{
		OwnerUserID:  "user-1",
		TargetChatID: 100,
		ScheduleType: "cron",
		CronExpr:     "*/5 * * * *",
		Prompt:       "Set cwd to /tmp/project. Run: python report.py",
		Active:       true,
	})
	if err != nil {
		t.Fatalf("CreateJob() error = %v", err)
	}

	job, err := service.store.GetJob(context.Background(), jobID)
	if err != nil {
		t.Fatalf("GetJob() error = %v", err)
	}
	if job.Cwd != "/tmp/project" {
		t.Fatalf("Cwd = %q, want /tmp/project", job.Cwd)
	}
}

func TestService_PauseResumeDeleteJob(t *testing.T) {
	t.Parallel()

	service := newTestCronService(t)
	ctx := context.Background()

	jobID, err := service.CreateJob(ctx, CronJob{
		OwnerUserID:  "user-1",
		TargetChatID: 100,
		ScheduleType: "once",
		RunAt:        timePtr(time.Date(2026, 3, 13, 9, 0, 0, 0, time.UTC)),
		Prompt:       "Lembrete",
		Active:       true,
	})
	if err != nil {
		t.Fatalf("CreateJob() error = %v", err)
	}

	if err := service.PauseJobByOwner(ctx, "user-1", jobID); err != nil {
		t.Fatalf("PauseJobByOwner() error = %v", err)
	}
	job, _ := service.store.GetJob(ctx, jobID)
	if job.Active {
		t.Fatalf("expected paused job")
	}

	if err := service.ResumeJobByOwner(ctx, "user-1", jobID); err != nil {
		t.Fatalf("ResumeJobByOwner() error = %v", err)
	}
	job, _ = service.store.GetJob(ctx, jobID)
	if !job.Active {
		t.Fatalf("expected resumed job")
	}

	if err := service.DeleteJobByOwner(ctx, "user-1", jobID); err != nil {
		t.Fatalf("DeleteJobByOwner() error = %v", err)
	}
	job, err = service.store.GetJob(ctx, jobID)
	if err != nil {
		t.Fatalf("GetJob() after delete error = %v", err)
	}
	if job != nil {
		t.Fatalf("expected deleted job to be absent")
	}
}

func TestService_OwnerScopedMutations(t *testing.T) {
	t.Parallel()

	service := newTestCronService(t)
	ctx := context.Background()
	runAt := timePtr(time.Date(2026, 3, 13, 9, 0, 0, 0, time.UTC))

	jobA, err := service.CreateJob(ctx, CronJob{
		ID:           "alpha-job-one",
		OwnerUserID:  "owner-a",
		TargetChatID: 100,
		ScheduleType: "once",
		RunAt:        runAt,
		Prompt:       "job a",
		Active:       true,
	})
	if err != nil {
		t.Fatalf("CreateJob(jobA) error = %v", err)
	}
	jobB, err := service.CreateJob(ctx, CronJob{
		ID:           "beta-job-two",
		OwnerUserID:  "owner-b",
		TargetChatID: 200,
		ScheduleType: "once",
		RunAt:        runAt,
		Prompt:       "job b",
		Active:       true,
	})
	if err != nil {
		t.Fatalf("CreateJob(jobB) error = %v", err)
	}

	// Mutations with the wrong owner fail and leave the job unchanged.
	if err := service.DeleteJobByOwner(ctx, "owner-b", jobA); err == nil {
		t.Fatal("DeleteJobByOwner with wrong owner succeeded")
	}
	if got, _ := service.store.GetJob(ctx, jobA); got == nil {
		t.Fatal("DeleteJobByOwner with wrong owner deleted the job")
	}
	if err := service.PauseJobByOwner(ctx, "owner-b", jobA); err == nil {
		t.Fatal("PauseJobByOwner with wrong owner succeeded")
	}
	if got, _ := service.store.GetJob(ctx, jobA); !got.Active {
		t.Fatal("PauseJobByOwner with wrong owner paused the job")
	}

	// A prefix resolves and mutates only for the owning user.
	if err := service.PauseJobByOwner(ctx, "owner-a", "alpha"); err != nil {
		t.Fatalf("PauseJobByOwner(owner-a) error = %v", err)
	}
	if got, _ := service.store.GetJob(ctx, jobA); got.Active {
		t.Fatal("PauseJobByOwner(owner-a) did not pause the job")
	}

	if err := service.ResumeJobByOwner(ctx, "owner-b", jobA); err == nil {
		t.Fatal("ResumeJobByOwner with wrong owner succeeded")
	}
	if got, _ := service.store.GetJob(ctx, jobA); got.Active {
		t.Fatal("ResumeJobByOwner with wrong owner resumed the job")
	}
	if err := service.ResumeJobByOwner(ctx, "owner-a", "alpha"); err != nil {
		t.Fatalf("ResumeJobByOwner(owner-a) error = %v", err)
	}
	if got, _ := service.store.GetJob(ctx, jobA); !got.Active {
		t.Fatal("ResumeJobByOwner(owner-a) did not resume the job")
	}

	if err := service.DeleteJobByOwner(ctx, "owner-a", "alpha"); err != nil {
		t.Fatalf("DeleteJobByOwner(owner-a) error = %v", err)
	}
	if got, _ := service.store.GetJob(ctx, jobA); got != nil {
		t.Fatal("DeleteJobByOwner(owner-a) did not delete the job")
	}
	if got, _ := service.store.GetJob(ctx, jobB); got == nil {
		t.Fatal("owner-a mutation affected owner-b's job")
	}

	// An empty owner is rejected before resolving anything.
	if err := service.DeleteJobByOwner(ctx, "", jobB); err == nil {
		t.Fatal("DeleteJobByOwner with empty owner succeeded")
	}
	if err := service.PauseJobByOwner(ctx, "", jobB); err == nil {
		t.Fatal("PauseJobByOwner with empty owner succeeded")
	}
	if err := service.ResumeJobByOwner(ctx, "", jobB); err == nil {
		t.Fatal("ResumeJobByOwner with empty owner succeeded")
	}
	if got, _ := service.store.GetJob(ctx, jobB); got == nil || !got.Active {
		t.Fatal("owner-less mutations changed owner-b's job")
	}
}

func timePtr(v time.Time) *time.Time {
	return &v
}
