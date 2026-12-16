package cron

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeCronStore struct {
	mu              sync.Mutex
	dueJobs         []CronJob
	jobs            map[string]CronJob
	executions      []CronExecution
	listDueJobsErr  error
	updateJobErr    error
	recordExecErr   error
	listDueJobsSeen []time.Time
}

func (f *fakeCronStore) CreateJob(ctx context.Context, job CronJob) error {
	if f.jobs == nil {
		f.jobs = make(map[string]CronJob)
	}
	f.jobs[job.ID] = job
	return nil
}

func (f *fakeCronStore) UpdateJob(ctx context.Context, job CronJob) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.updateJobErr != nil {
		return f.updateJobErr
	}
	if f.jobs == nil {
		f.jobs = make(map[string]CronJob)
	}
	f.jobs[job.ID] = job
	return nil
}

func (f *fakeCronStore) DeleteJob(ctx context.Context, jobID string) error {
	delete(f.jobs, jobID)
	return nil
}

func (f *fakeCronStore) GetJob(ctx context.Context, jobID string) (*CronJob, error) {
	job, ok := f.jobs[jobID]
	if !ok {
		return nil, nil
	}
	copy := job
	return &copy, nil
}

func (f *fakeCronStore) ListJobsByChat(ctx context.Context, chatID int64) ([]CronJob, error) {
	var result []CronJob
	for _, job := range f.jobs {
		if job.TargetChatID == chatID {
			result = append(result, job)
		}
	}
	return result, nil
}

func (f *fakeCronStore) ListDueJobs(ctx context.Context, now time.Time, limit int) ([]CronJob, error) {
	f.listDueJobsSeen = append(f.listDueJobsSeen, now)
	if f.listDueJobsErr != nil {
		return nil, f.listDueJobsErr
	}
	return f.dueJobs, nil
}

func (f *fakeCronStore) RecordExecution(ctx context.Context, exec CronExecution) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.recordExecErr != nil {
		return f.recordExecErr
	}
	f.executions = append(f.executions, exec)
	return nil
}

func (f *fakeCronStore) RecordExecutionTx(ctx context.Context, _ *sql.Tx, exec CronExecution) error {
	return f.RecordExecution(ctx, exec)
}

func (f *fakeCronStore) UpdateExecutionTx(ctx context.Context, _ *sql.Tx, exec CronExecution) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.executions {
		if f.executions[i].ID == exec.ID {
			f.executions[i] = exec
			return nil
		}
	}
	return fmt.Errorf("cron execution %s not found", exec.ID)
}

func (f *fakeCronStore) DeleteExecution(ctx context.Context, executionID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	filtered := make([]CronExecution, 0, len(f.executions))
	for _, exec := range f.executions {
		if exec.ID != executionID {
			filtered = append(filtered, exec)
		}
	}
	f.executions = filtered
	return nil
}

func (f *fakeCronStore) ReconcileStaleExecutions(ctx context.Context, now time.Time) (int, error) {
	reconciled := 0
	for i := range f.executions {
		if f.executions[i].Status != ExecutionStatusRunning {
			continue
		}
		f.executions[i].Status = ExecutionStatusInterrupted
		f.executions[i].FinishedAt = &now
		f.executions[i].ErrorMessage = "daemon restarted before the run completed"
		if job, ok := f.jobs[f.executions[i].JobID]; ok {
			job.LastStatus = ExecutionStatusInterrupted
			job.LastError = f.executions[i].ErrorMessage
			job.LastRunAt = &now
			if job.ScheduleType == "once" {
				job.Active = false
				job.NextRunAt = nil
			}
			f.jobs[job.ID] = job
		}
		reconciled++
	}
	return reconciled, nil
}

func (f *fakeCronStore) UpdateJobTx(ctx context.Context, _ *sql.Tx, job CronJob) error {
	return f.UpdateJob(ctx, job)
}

func (f *fakeCronStore) WithTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	return fn(nil)
}

func (f *fakeCronStore) ResolveJobIDForOwner(ctx context.Context, ownerUserID, prefix string) (string, error) {
	if strings.TrimSpace(ownerUserID) == "" {
		return "", fmt.Errorf("owner user id is required to resolve a cron job")
	}
	if strings.ContainsAny(prefix, "%_") {
		return "", fmt.Errorf("invalid job id prefix: %q", prefix)
	}
	var matches []string
	for id, job := range f.jobs {
		if job.OwnerUserID != ownerUserID {
			continue
		}
		if len(id) >= len(prefix) && id[:len(prefix)] == prefix {
			matches = append(matches, id)
		}
	}
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("cron job %s not found", prefix)
	case 1:
		return matches[0], nil
	default:
		return "", fmt.Errorf("ambiguous job id prefix %q matches %d jobs", prefix, len(matches))
	}
}

func (f *fakeCronStore) ListExecutionsByJob(ctx context.Context, jobID string) ([]CronExecution, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var result []CronExecution
	for _, exec := range f.executions {
		if exec.JobID == jobID {
			result = append(result, exec)
		}
	}
	return result, nil
}

func (f *fakeCronStore) ListJobsByOwner(ctx context.Context, ownerUserID string) ([]CronJob, error) {
	var result []CronJob
	for _, job := range f.jobs {
		if job.OwnerUserID == ownerUserID {
			result = append(result, job)
		}
	}
	return result, nil
}

func (f *fakeCronStore) GetJobByOwnerAndID(ctx context.Context, ownerUserID, jobID string) (*CronJob, error) {
	for id, job := range f.jobs {
		if id == jobID && job.OwnerUserID == ownerUserID {
			copy := job
			return &copy, nil
		}
	}
	return nil, nil
}

func (f *fakeCronStore) DeleteJobByOwnerAndID(ctx context.Context, ownerUserID, jobID string) error {
	job, err := f.GetJobByOwnerAndID(ctx, ownerUserID, jobID)
	if err != nil {
		return err
	}
	if job == nil {
		return fmt.Errorf("cron job %s not found", jobID)
	}
	delete(f.jobs, jobID)
	return nil
}

func (f *fakeCronStore) PauseJobByOwnerAndID(ctx context.Context, ownerUserID, jobID string) error {
	job, err := f.GetJobByOwnerAndID(ctx, ownerUserID, jobID)
	if err != nil {
		return err
	}
	if job == nil {
		return fmt.Errorf("cron job %s not found", jobID)
	}
	job.Active = false
	f.jobs[jobID] = *job
	return nil
}

func (f *fakeCronStore) ResumeJobByOwnerAndID(ctx context.Context, ownerUserID, jobID string) error {
	job, err := f.GetJobByOwnerAndID(ctx, ownerUserID, jobID)
	if err != nil {
		return err
	}
	if job == nil {
		return fmt.Errorf("cron job %s not found", jobID)
	}
	job.Active = true
	f.jobs[jobID] = *job
	return nil
}

type fakeCronRuntime struct {
	results       map[string]string
	resultDetails map[string]ExecutionResult
	errors        map[string]error
	seen          []string
}

func (f *fakeCronRuntime) ExecuteJob(ctx context.Context, job CronJob) (*ExecutionResult, error) {
	f.seen = append(f.seen, job.ID)
	if err := f.errors[job.ID]; err != nil {
		return nil, err
	}
	if detail, ok := f.resultDetails[job.ID]; ok {
		return &detail, nil
	}
	return &ExecutionResult{Output: f.results[job.ID]}, nil
}

type staticClock struct {
	now time.Time
}

func (c staticClock) Now() time.Time {
	return c.now
}

func TestComputeNextRun_EveryFiveMinutes(t *testing.T) {
	base := time.Date(2026, 3, 22, 10, 0, 0, 0, time.UTC)
	next, err := computeNextRun("*/5 * * * *", base)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 3, 22, 10, 5, 0, 0, time.UTC)
	if !next.Equal(want) {
		t.Errorf("got %v, want %v", next, want)
	}
}

func TestComputeNextRun_DailyAt9AM(t *testing.T) {
	base := time.Date(2026, 3, 22, 10, 0, 0, 0, time.UTC)
	next, err := computeNextRun("0 9 * * *", base)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 3, 23, 9, 0, 0, 0, time.UTC)
	if !next.Equal(want) {
		t.Errorf("got %v, want %v", next, want)
	}
}

func TestComputeNextRun_WeekdaysOnly(t *testing.T) {
	// Friday 2026-03-27
	base := time.Date(2026, 3, 27, 18, 0, 0, 0, time.UTC)
	next, err := computeNextRun("0 9 * * 1-5", base)
	if err != nil {
		t.Fatal(err)
	}
	// Should skip Sat+Sun → Monday 2026-03-30
	if next.Weekday() != time.Monday {
		t.Errorf("expected Monday, got %v (%v)", next.Weekday(), next)
	}
}

func TestComputeNextRun_InvalidExpr(t *testing.T) {
	_, err := computeNextRun("not a cron", time.Now())
	if err == nil {
		t.Error("expected error for invalid expression")
	}
}

func TestScheduler_RunDueJobs_ExecutesDueRecurringJobAndSchedulesNextRun(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 12, 10, 0, 0, 0, time.UTC)
	nextExpected := time.Date(2026, 3, 12, 10, 5, 0, 0, time.UTC)

	store := &fakeCronStore{
		jobs: map[string]CronJob{},
		dueJobs: []CronJob{
			{
				ID:           "job-recurring",
				OwnerUserID:  "user-1",
				TargetChatID: 100,
				ScheduleType: "cron",
				CronExpr:     "*/5 * * * *",
				Prompt:       "check status",
				Active:       true,
				LastStatus:   "idle",
			},
		},
	}
	runtime := &fakeCronRuntime{
		results: map[string]string{"job-recurring": "all good"},
	}

	scheduler, err := NewScheduler(store, runtime, staticClock{now: now}, SchedulerConfig{PollInterval: time.Minute})
	if err != nil {
		t.Fatalf("NewScheduler() error = %v", err)
	}

	processed, err := scheduler.RunDueJobs(context.Background())
	if err != nil {
		t.Fatalf("RunDueJobs() error = %v", err)
	}
	if processed != 1 {
		t.Fatalf("expected 1 processed job, got %d", processed)
	}
	if len(runtime.seen) != 1 || runtime.seen[0] != "job-recurring" {
		t.Fatalf("unexpected executed jobs: %#v", runtime.seen)
	}

	job := store.jobs["job-recurring"]
	if job.LastStatus != "success" {
		t.Fatalf("expected job status success, got %q", job.LastStatus)
	}
	if job.NextRunAt == nil || !job.NextRunAt.Equal(nextExpected) {
		t.Fatalf("unexpected next run at: %#v", job.NextRunAt)
	}
	if len(store.executions) != 1 || store.executions[0].Status != "success" {
		t.Fatalf("expected one successful execution, got %#v", store.executions)
	}
}

func TestScheduler_RunDueJobs_DeactivatesOnceJobAfterSuccess(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 12, 10, 0, 0, 0, time.UTC)
	runAt := now.Add(-time.Minute)

	store := &fakeCronStore{
		jobs: map[string]CronJob{},
		dueJobs: []CronJob{
			{
				ID:           "job-once",
				OwnerUserID:  "user-1",
				TargetChatID: 100,
				ScheduleType: "once",
				RunAt:        &runAt,
				Prompt:       "remind me",
				Active:       true,
				NextRunAt:    &runAt,
				LastStatus:   "idle",
			},
		},
	}
	runtime := &fakeCronRuntime{
		results: map[string]string{"job-once": "done once"},
	}

	scheduler, err := NewScheduler(store, runtime, staticClock{now: now}, SchedulerConfig{PollInterval: time.Minute})
	if err != nil {
		t.Fatalf("NewScheduler() error = %v", err)
	}

	processed, err := scheduler.RunDueJobs(context.Background())
	if err != nil {
		t.Fatalf("RunDueJobs() error = %v", err)
	}
	if processed != 1 {
		t.Fatalf("expected 1 processed job, got %d", processed)
	}

	job := store.jobs["job-once"]
	if job.Active {
		t.Fatalf("expected once job to be deactivated after success")
	}
	if job.NextRunAt != nil {
		t.Fatalf("expected once job next run to be cleared, got %#v", job.NextRunAt)
	}
}

func TestScheduler_PersistsMetricsSeparatelyFromTurns(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 12, 10, 0, 0, 0, time.UTC)
	store := &fakeCronStore{
		jobs: map[string]CronJob{},
		dueJobs: []CronJob{{
			ID:           "job-known-metrics",
			OwnerUserID:  "user-1",
			TargetChatID: 100,
			ScheduleType: "once",
			RunAt:        &now,
			Prompt:       "report",
			Active:       true,
			LastStatus:   "idle",
		}},
	}
	runtime := &fakeCronRuntime{
		resultDetails: map[string]ExecutionResult{
			"job-known-metrics": {
				Output:         "report ready",
				MetricsVersion: ExecutionMetricsVersion,
				Turns:          2,
				InputTokens:    900,
				OutputTokens:   100,
			},
		},
	}

	scheduler, err := NewScheduler(store, runtime, staticClock{now: now}, SchedulerConfig{PollInterval: time.Minute})
	if err != nil {
		t.Fatalf("NewScheduler() error = %v", err)
	}
	if _, err := scheduler.RunDueJobs(context.Background()); err != nil {
		t.Fatalf("RunDueJobs() error = %v", err)
	}
	if len(store.executions) != 1 {
		t.Fatalf("expected one execution, got %#v", store.executions)
	}
	exec := store.executions[0]
	if exec.Turns != 2 {
		t.Fatalf("Turns = %d, want 2", exec.Turns)
	}
	if exec.InputTokens != 900 || exec.OutputTokens != 100 {
		t.Fatalf("tokens = (%d, %d), want (900, 100)", exec.InputTokens, exec.OutputTokens)
	}
	if !exec.UsageKnown() {
		t.Fatal("UsageKnown() = false, want true")
	}
	total, ok := exec.TotalTokens()
	if !ok || total != 1000 {
		t.Fatalf("TotalTokens() = (%d, %v), want (1000, true)", total, ok)
	}
	if total == exec.Turns {
		t.Fatalf("token total %d must not be derived from turns %d", total, exec.Turns)
	}
}

func TestScheduler_PersistsOnlyVerifiedIncrementForResumedSession(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 12, 10, 0, 0, 0, time.UTC)
	store := &fakeCronStore{
		jobs: map[string]CronJob{},
		dueJobs: []CronJob{{
			ID:           "job-resumed",
			OwnerUserID:  "user-1",
			TargetChatID: 100,
			ScheduleType: "once",
			RunAt:        &now,
			Prompt:       "continue",
			Active:       true,
			LastStatus:   "idle",
		}},
	}
	// The runtime already subtracted the resumed baseline and reported only
	// the verified increment; persistence must store it verbatim.
	runtime := &fakeCronRuntime{
		resultDetails: map[string]ExecutionResult{
			"job-resumed": {
				Output:         "continued",
				MetricsVersion: ExecutionMetricsVersion,
				Turns:          1,
				InputTokens:    120,
				OutputTokens:   30,
			},
		},
	}

	scheduler, err := NewScheduler(store, runtime, staticClock{now: now}, SchedulerConfig{PollInterval: time.Minute})
	if err != nil {
		t.Fatalf("NewScheduler() error = %v", err)
	}
	if _, err := scheduler.RunDueJobs(context.Background()); err != nil {
		t.Fatalf("RunDueJobs() error = %v", err)
	}
	exec := store.executions[0]
	if exec.InputTokens != 120 || exec.OutputTokens != 30 || exec.Turns != 1 {
		t.Fatalf("metrics = input:%d output:%d turns:%d, want 120/30/1", exec.InputTokens, exec.OutputTokens, exec.Turns)
	}
	if total, ok := exec.TotalTokens(); !ok || total != 150 {
		t.Fatalf("TotalTokens() = (%d, %v), want (150, true)", total, ok)
	}
}

func TestScheduler_StoresUnknownMetricsWithoutEstimation(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 12, 10, 0, 0, 0, time.UTC)
	store := &fakeCronStore{
		jobs: map[string]CronJob{},
		dueJobs: []CronJob{{
			ID:           "job-unknown-metrics",
			OwnerUserID:  "user-1",
			TargetChatID: 100,
			ScheduleType: "once",
			RunAt:        &now,
			Prompt:       "report",
			Active:       true,
			LastStatus:   "idle",
		}},
	}
	runtime := &fakeCronRuntime{
		resultDetails: map[string]ExecutionResult{
			"job-unknown-metrics": {
				Output: "legacy runtime result",
				Turns:  3,
			},
		},
	}

	scheduler, err := NewScheduler(store, runtime, staticClock{now: now}, SchedulerConfig{PollInterval: time.Minute})
	if err != nil {
		t.Fatalf("NewScheduler() error = %v", err)
	}
	if _, err := scheduler.RunDueJobs(context.Background()); err != nil {
		t.Fatalf("RunDueJobs() error = %v", err)
	}
	exec := store.executions[0]
	if exec.MetricsVersion != 0 || exec.UsageKnown() {
		t.Fatalf("MetricsVersion=%d UsageKnown=%v, want unknown", exec.MetricsVersion, exec.UsageKnown())
	}
	if total, ok := exec.TotalTokens(); ok || total != 0 {
		t.Fatalf("TotalTokens() = (%d, %v), want (0, false)", total, ok)
	}
	if exec.Turns != 0 || exec.InputTokens != 0 || exec.OutputTokens != 0 {
		t.Fatalf("unversioned metrics were persisted: turns=%d input=%d output=%d", exec.Turns, exec.InputTokens, exec.OutputTokens)
	}
}

func TestScheduler_RunDueJobs_RecordsFailureAndKeepsRecurringJobActive(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 12, 10, 0, 0, 0, time.UTC)

	store := &fakeCronStore{
		jobs: map[string]CronJob{},
		dueJobs: []CronJob{
			{
				ID:           "job-failing",
				OwnerUserID:  "user-1",
				TargetChatID: 100,
				ScheduleType: "cron",
				CronExpr:     "*/5 * * * *",
				Prompt:       "this fails",
				Active:       true,
				LastStatus:   "idle",
			},
		},
	}
	runtime := &fakeCronRuntime{
		errors: map[string]error{"job-failing": errors.New("runtime failed")},
	}

	scheduler, err := NewScheduler(store, runtime, staticClock{now: now}, SchedulerConfig{PollInterval: time.Minute})
	if err != nil {
		t.Fatalf("NewScheduler() error = %v", err)
	}

	processed, err := scheduler.RunDueJobs(context.Background())
	if err != nil {
		t.Fatalf("RunDueJobs() error = %v", err)
	}
	if processed != 1 {
		t.Fatalf("expected 1 processed job, got %d", processed)
	}

	job := store.jobs["job-failing"]
	if job.LastStatus != "failed" {
		t.Fatalf("expected failed status, got %q", job.LastStatus)
	}
	if job.LastError == "" {
		t.Fatalf("expected last error to be persisted")
	}
	if !job.Active {
		t.Fatalf("expected recurring failing job to remain active")
	}
	if len(store.executions) != 1 || store.executions[0].Status != "failed" {
		t.Fatalf("expected one failed execution, got %#v", store.executions)
	}
}

func TestScheduler_RunDueJobs_PropagatesStoreError(t *testing.T) {
	t.Parallel()

	expectedErr := errors.New("db unavailable")
	store := &fakeCronStore{
		jobs:           map[string]CronJob{},
		listDueJobsErr: expectedErr,
	}
	runtime := &fakeCronRuntime{}

	scheduler, err := NewScheduler(store, runtime, staticClock{now: time.Now().UTC()}, SchedulerConfig{PollInterval: time.Minute})
	if err != nil {
		t.Fatalf("NewScheduler() error = %v", err)
	}

	_, err = scheduler.RunDueJobs(context.Background())
	if !errors.Is(err, expectedErr) {
		t.Fatalf("expected store error %v, got %v", expectedErr, err)
	}
}

func TestComputeNextRunInLocation_ReturnsUTC(t *testing.T) {
	// "0 9 * * *" = 09:00 daily
	// after = 2026-06-02 08:30 UTC = 05:30 local → next run = 09:00 local = 12:00 UTC
	after := time.Date(2026, 6, 2, 8, 30, 0, 0, time.UTC)
	next, err := computeNextRunInLocation("0 9 * * *", after, "America/Sao_Paulo")
	if err != nil {
		t.Fatalf("computeNextRunInLocation: %v", err)
	}
	if next.Location() != time.UTC {
		t.Errorf("next.Location() = %v, want UTC", next.Location())
	}
	expectedUTC := time.Date(2026, 6, 2, 12, 0, 0, 0, time.UTC)
	if !next.Equal(expectedUTC) {
		t.Errorf("next = %v, want %v", next, expectedUTC)
	}
}

func TestComputeNextRunInLocation_ListDueJobsCompat(t *testing.T) {
	// Create a recurring job at 09:00 America/Sao_Paulo
	expr := "0 9 * * *"
	now := time.Date(2026, 6, 2, 8, 0, 0, 0, time.UTC)
	nextRun, err := computeNextRunInLocation(expr, now, "America/Sao_Paulo")
	if err != nil {
		t.Fatalf("computeNextRunInLocation: %v", err)
	}
	// nextRun should be 12:00 UTC on the same day
	if nextRun.Location() != time.UTC {
		t.Errorf("nextRun not UTC: %v", nextRun.Location())
	}

	// Simulate ListDueJobs check: now >= nextRun
	dueCheck := time.Date(2026, 6, 2, 12, 0, 0, 0, time.UTC)
	if !nextRun.Before(dueCheck) && !nextRun.Equal(dueCheck) {
		t.Errorf("nextRun %v not <= dueCheck %v", nextRun, dueCheck)
	}
}

// M5: invalid cron expression deactivates the job and records a failed execution.
func TestScheduler_RunDueJobs_InvalidCronDeactivatesJob(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 12, 10, 0, 0, 0, time.UTC)

	store := &fakeCronStore{
		jobs: map[string]CronJob{},
		dueJobs: []CronJob{
			{
				ID:           "job-bad-cron",
				OwnerUserID:  "user-1",
				TargetChatID: 100,
				ScheduleType: "cron",
				CronExpr:     "invalid * * * *",
				Prompt:       "bad cron job",
				Active:       true,
				LastStatus:   "idle",
			},
		},
	}
	runtime := &fakeCronRuntime{
		results: map[string]string{"job-bad-cron": "ran before invalid cron checked"},
		errors:  map[string]error{"job-bad-cron": errors.New("runtime error before cron parse failure")},
	}

	scheduler, err := NewScheduler(store, runtime, staticClock{now: now}, SchedulerConfig{PollInterval: time.Minute})
	if err != nil {
		t.Fatalf("NewScheduler() error = %v", err)
	}

	processed, err := scheduler.RunDueJobs(context.Background())
	if err != nil {
		t.Fatalf("RunDueJobs() error = %v", err)
	}
	if processed != 1 {
		t.Fatalf("expected 1 processed job, got %d", processed)
	}

	job := store.jobs["job-bad-cron"]
	if job.Active {
		t.Fatal("expected job to be deactivated after invalid cron expression")
	}
	if job.NextRunAt != nil {
		t.Fatalf("expected NextRunAt to be nil, got %#v", job.NextRunAt)
	}
	if job.LastStatus != "failed" {
		t.Fatalf("expected job LastStatus=failed, got %q", job.LastStatus)
	}
	if len(store.executions) != 1 || store.executions[0].Status != "failed" {
		t.Fatalf("expected one failed execution, got %#v", store.executions)
	}
	// Verify run error is preserved alongside the cron scheduling error.
	exec := store.executions[0]
	if exec.ErrorMessage == "" {
		t.Fatal("expected error message to include both run and cron errors")
	}
	if !strings.Contains(exec.ErrorMessage, "runtime error before cron parse failure") {
		t.Errorf("expected error to contain runtime error, got %q", exec.ErrorMessage)
	}
	if !strings.Contains(exec.ErrorMessage, "invalid cron expression") {
		t.Errorf("expected error to contain cron parse error, got %q", exec.ErrorMessage)
	}
}

func TestComputeNextRunInLocation_EmptyTzIsUTC(t *testing.T) {
	after := time.Date(2026, 6, 2, 8, 30, 0, 0, time.UTC)
	next, err := computeNextRunInLocation("0 9 * * *", after, "")
	if err != nil {
		t.Fatalf("computeNextRunInLocation: %v", err)
	}
	if next.Location() != time.UTC {
		t.Errorf("next.Location() = %v, want UTC", next.Location())
	}
	expectedUTC := time.Date(2026, 6, 2, 9, 0, 0, 0, time.UTC)
	if !next.Equal(expectedUTC) {
		t.Errorf("next = %v, want %v", next, expectedUTC)
	}
}

func TestSchedulerWaitReturnsAfterStartStops(t *testing.T) {
	s, err := NewScheduler(&fakeCronStore{}, &fakeCronRuntime{}, nil, SchedulerConfig{PollInterval: time.Hour})
	if err != nil {
		t.Fatalf("NewScheduler: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	startErr := make(chan error, 1)
	go func() { startErr <- s.Start(ctx) }()
	cancel()

	waitCtx, waitCancel := context.WithTimeout(context.Background(), time.Second)
	defer waitCancel()
	if err := s.Wait(waitCtx); err != nil {
		t.Fatalf("Wait() = %v, want nil", err)
	}
	if err := <-startErr; !errors.Is(err, context.Canceled) {
		t.Fatalf("Start() = %v, want context.Canceled", err)
	}
}

func TestSchedulerWaitHonorsContextBeforeStartStops(t *testing.T) {
	s, err := NewScheduler(&fakeCronStore{}, &fakeCronRuntime{}, nil, SchedulerConfig{PollInterval: time.Hour})
	if err != nil {
		t.Fatalf("NewScheduler: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Wait() = %v, want context.Canceled", err)
	}
}
