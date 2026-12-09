package cron

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

type barrierRuntime struct {
	started chan string
	release chan struct{}
}

func (r *barrierRuntime) ExecuteJob(ctx context.Context, job CronJob) (*ExecutionResult, error) {
	select {
	case r.started <- job.ID:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case <-r.release:
		return &ExecutionResult{Output: "ok"}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestSchedulerRunsTwoJobsConcurrently(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	store := &fakeCronStore{dueJobs: []CronJob{
		{ID: "concurrent-a", ScheduleType: "cron", CronExpr: "*/5 * * * *", Prompt: "a", Active: true, LastStatus: "idle"},
		{ID: "concurrent-b", ScheduleType: "cron", CronExpr: "*/5 * * * *", Prompt: "b", Active: true, LastStatus: "idle"},
	}}
	runtime := &barrierRuntime{started: make(chan string, 2), release: make(chan struct{})}
	scheduler, err := NewScheduler(store, runtime, staticClock{now: now}, SchedulerConfig{Concurrency: 2})
	if err != nil {
		t.Fatalf("NewScheduler() error = %v", err)
	}

	result := make(chan error, 1)
	go func() {
		_, runErr := scheduler.RunDueJobs(context.Background())
		result <- runErr
	}()

	started := make([]string, 0, 2)
	deadline := time.After(2 * time.Second)
	for len(started) < 2 {
		select {
		case id := <-runtime.started:
			started = append(started, id)
		case <-deadline:
			t.Fatalf("only %d job(s) started before timeout; concurrency is not 2", len(started))
		}
	}
	close(runtime.release)
	if err := <-result; err != nil {
		t.Fatalf("RunDueJobs() error = %v", err)
	}
}

type countingRuntime struct {
	active int32
	max    int32
	delay  time.Duration
}

func (r *countingRuntime) ExecuteJob(ctx context.Context, job CronJob) (*ExecutionResult, error) {
	current := atomic.AddInt32(&r.active, 1)
	for {
		observed := atomic.LoadInt32(&r.max)
		if current <= observed || atomic.CompareAndSwapInt32(&r.max, observed, current) {
			break
		}
	}
	time.Sleep(r.delay)
	atomic.AddInt32(&r.active, -1)
	return &ExecutionResult{Output: "ok"}, nil
}

func TestSchedulerBoundsConcurrencyToTwo(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	store := &fakeCronStore{dueJobs: []CronJob{
		{ID: "bound-a", ScheduleType: "cron", CronExpr: "*/5 * * * *", Prompt: "a", Active: true, LastStatus: "idle"},
		{ID: "bound-b", ScheduleType: "cron", CronExpr: "*/5 * * * *", Prompt: "b", Active: true, LastStatus: "idle"},
		{ID: "bound-c", ScheduleType: "cron", CronExpr: "*/5 * * * *", Prompt: "c", Active: true, LastStatus: "idle"},
	}}
	runtime := &countingRuntime{delay: 20 * time.Millisecond}
	scheduler, err := NewScheduler(store, runtime, staticClock{now: now}, SchedulerConfig{})
	if err != nil {
		t.Fatalf("NewScheduler() error = %v", err)
	}

	processed, err := scheduler.RunDueJobs(context.Background())
	if err != nil {
		t.Fatalf("RunDueJobs() error = %v", err)
	}
	if processed != 3 {
		t.Fatalf("processed = %d, want 3", processed)
	}
	if got := atomic.LoadInt32(&runtime.max); got != 2 {
		t.Fatalf("max concurrent jobs = %d, want 2", got)
	}
}
