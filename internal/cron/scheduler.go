package cron

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/igormaneschy/aurelia/pkg/idgen"
	robfigcron "github.com/robfig/cron/v3"
)

const defaultCronConcurrency = 2

// Scheduler polls for due cron jobs and executes them.
type Scheduler struct {
	store   Store
	runtime Runtime
	clock   Clock
	config  SchedulerConfig
	running sync.Map // jobID → struct{} to prevent concurrent execution
	done    chan struct{}
	dueMu   sync.Mutex
	cursor  *dueCursor
}

// NewScheduler creates a cron scheduler.
func NewScheduler(store Store, runtime Runtime, clock Clock, config SchedulerConfig) (*Scheduler, error) {
	if store == nil {
		return nil, fmt.Errorf("cron store is required")
	}
	if runtime == nil {
		return nil, fmt.Errorf("cron runtime is required")
	}
	if clock == nil {
		clock = realClock{}
	}
	if config.PollInterval <= 0 {
		config.PollInterval = time.Minute
	}
	if config.Concurrency <= 0 {
		config.Concurrency = defaultCronConcurrency
	}
	return &Scheduler{
		store:   store,
		runtime: runtime,
		clock:   clock,
		config:  config,
		done:    make(chan struct{}),
	}, nil
}

// RunDueJobs executes all jobs that are due, with at most
// SchedulerConfig.Concurrency jobs running at once.
func (s *Scheduler) RunDueJobs(ctx context.Context) (int, error) {
	now := s.clock.Now().UTC()
	jobs, err := s.listDuePage(ctx, now)
	if err != nil {
		return 0, err
	}

	processed := 0
	var persistErrs []error
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, s.config.Concurrency)

loop:
	for _, job := range jobs {
		if ctx.Err() != nil {
			break
		}
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			break loop
		}
		if ctx.Err() != nil {
			<-sem
			break
		}

		wg.Add(1)
		go func(job CronJob) {
			defer wg.Done()
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			if err := s.runSingleJob(ctx, now, job); err != nil {
				slog.Error("cron.scheduler: job result not persisted, continuing batch",
					"job_id", job.ID, "error", err)
				mu.Lock()
				persistErrs = append(persistErrs, fmt.Errorf("cron job %s: %w", job.ID, err))
				mu.Unlock()
				return
			}
			mu.Lock()
			processed++
			mu.Unlock()
		}(job)
	}
	wg.Wait()

	if err := ctx.Err(); err != nil {
		persistErrs = append(persistErrs, err)
	}
	return processed, errors.Join(persistErrs...)
}

// Start begins the scheduler polling loop. It closes the scheduler's done
// channel on return so Wait can drain the loop before shutdown closes shared
// resources.
func (s *Scheduler) Start(ctx context.Context) error {
	defer close(s.done)
	ticker := time.NewTicker(s.config.PollInterval)
	defer ticker.Stop()

	for {
		if _, err := s.RunDueJobs(ctx); err != nil && ctx.Err() == nil {
			slog.Error("cron.scheduler: RunDueJobs failed, continuing", "err", err)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// Wait blocks until Start has returned or ctx is done. Call it after
// cancelling the scheduler context during shutdown so an in-flight job's
// terminal write completes before the store and bridge are closed.
func (s *Scheduler) Wait(ctx context.Context) error {
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Scheduler) runSingleJob(ctx context.Context, now time.Time, job CronJob) error {
	if _, loaded := s.running.LoadOrStore(job.ID, struct{}{}); loaded {
		return nil // already running
	}
	defer s.running.Delete(job.ID)

	startedAt := now
	slog.Info("cron.scheduler: executing job", "job_id", job.ID)

	exec := CronExecution{
		ID:        idgen.New(),
		JobID:     job.ID,
		StartedAt: startedAt,
		Status:    ExecutionStatusRunning,
	}
	if err := s.store.RecordExecution(ctx, exec); err != nil {
		return fmt.Errorf("record execution start: %w", err)
	}

	jobCtx, jobCancel := context.WithTimeout(ctx, 30*time.Minute)
	defer jobCancel()
	result, runErr := s.runtime.ExecuteJob(jobCtx, job)
	if occurrenceDeferred(runErr) {
		if err := s.store.DeleteExecution(ctx, exec.ID); err != nil {
			slog.Error("cron.scheduler: failed to remove provisional execution", "job_id", job.ID, "error", err)
		}
		return nil
	}
	finishedAt := s.clock.Now().UTC()
	exec.FinishedAt = &finishedAt

	if result != nil {
		exec.OutputSummary = result.Output
		exec.SessionID = result.SessionID
		exec.CostUSD = result.CostUSD
		// Persist only metrics stamped with the known version; unversioned
		// values stay unknown instead of being guessed into new columns.
		if result.MetricsVersion == ExecutionMetricsVersion {
			exec.MetricsVersion = result.MetricsVersion
			exec.Turns = result.Turns
			exec.InputTokens = result.InputTokens
			exec.OutputTokens = result.OutputTokens
		}
		exec.DeliveryStatus = result.DeliveryStatus
		exec.DeliveryError = result.DeliveryError
	}

	exec.Status = ExecutionStatusSuccess
	if runErr != nil {
		exec.Status = ExecutionStatusFailed
		if ctxErr := jobCtx.Err(); ctxErr != nil && errors.Is(runErr, ctxErr) {
			exec.Status = ExecutionStatusInterrupted
		}
		exec.ErrorMessage = runErr.Error()
	}
	job.LastStatus = exec.Status
	job.LastError = exec.ErrorMessage
	job.LastRunAt = &finishedAt

	if job.ScheduleType == "once" {
		job.Active = false
		job.NextRunAt = nil
	} else if strings.EqualFold(job.ScheduleType, "cron") {
		nextRunAt, err := computeNextRunInLocation(job.CronExpr, finishedAt, job.Timezone)
		if err != nil {
			slog.Error("cron.scheduler: invalid cron expression, deactivating job",
				"job_id", job.ID, "error", err)
			job.Active = false
			job.NextRunAt = nil
			exec.Status = ExecutionStatusFailed
			// Preserve any run error and append the scheduling error.
			schedErr := fmt.Sprintf("invalid cron expression: %v", err)
			if exec.ErrorMessage != "" {
				exec.ErrorMessage = exec.ErrorMessage + "; " + schedErr
			} else {
				exec.ErrorMessage = schedErr
			}
			job.LastStatus = ExecutionStatusFailed
			job.LastError = exec.ErrorMessage
		} else {
			job.NextRunAt = &nextRunAt
		}
	} else {
		slog.Warn("cron.scheduler: unknown schedule type, deactivating", "type", job.ScheduleType, "job_id", job.ID)
		job.Active = false
		job.NextRunAt = nil
	}

	return s.persistExecution(ctx, job, exec)
}

func (s *Scheduler) persistExecution(ctx context.Context, job CronJob, exec CronExecution) error {
	// The terminal write must survive cancellation of the run or poll, but
	// cannot hold shutdown open indefinitely.
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return s.store.WithTx(persistCtx, func(tx *sql.Tx) error {
		if err := s.store.UpdateExecutionTx(persistCtx, tx, exec); err != nil {
			return err
		}
		return s.store.UpdateJobTx(persistCtx, tx, job)
	})
}

// computeNextRun calculates the next run time for a standard cron expression.
// Uses UTC for backward compatibility.
func computeNextRun(expr string, after time.Time) (time.Time, error) {
	parser := robfigcron.NewParser(robfigcron.Minute | robfigcron.Hour | robfigcron.Dom | robfigcron.Month | robfigcron.Dow)
	sched, err := parser.Parse(expr)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid cron expression %q: %w", expr, err)
	}
	return sched.Next(after), nil
}

// ValidateCronExpr reports whether expr is a schedulable cron expression
// when interpreted in tzName from after onward. It reuses the scheduler's
// own parser so callers can refuse an invented expression with a friendly
// message instead of a raw command error.
func ValidateCronExpr(expr string, after time.Time, tzName string) error {
	_, err := computeNextRunInLocation(expr, after, tzName)
	return err
}

// computeNextRunInLocation calculates the next run time for a cron expression
// interpreted in the given timezone. Empty tzName means UTC.
func computeNextRunInLocation(expr string, after time.Time, tzName string) (time.Time, error) {
	tzName = strings.TrimSpace(tzName)
	loc := time.UTC
	if tzName != "" {
		var err error
		loc, err = time.LoadLocation(tzName)
		if err != nil {
			return time.Time{}, fmt.Errorf("invalid timezone %q for cron expr %q: %w", tzName, expr, err)
		}
	}
	parser := robfigcron.NewParser(robfigcron.Minute | robfigcron.Hour | robfigcron.Dom | robfigcron.Month | robfigcron.Dow)
	sched, err := parser.Parse(expr)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid cron expression %q: %w", expr, err)
	}
	// Interpret `after` in the job's timezone so the cron parser
	// evaluates the expression relative to user-local wall-clock time.
	// Result is normalized to UTC so ListDueJobs comparisons with now.UTC() are correct.
	return sched.Next(after.In(loc)).UTC(), nil
}
