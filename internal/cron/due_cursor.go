package cron

import (
	"context"
	"time"
)

// dueJobsPerTick caps how many due jobs one tick examines.
const dueJobsPerTick = 50

// dueCursor is the (next_run_at, id) position after the last job a tick
// examined. Deferred occurrences keep their next_run_at, so a fixed head of the
// queue would starve later jobs; the cursor rotates through the queue across
// ticks. It is in memory: after a restart the queue is read from its head.
type dueCursor struct {
	nextRunAt time.Time
	jobID     string
}

// dueJobPager lists due jobs after a cursor. SQLiteCronStore implements it;
// other stores keep the head-of-queue listing.
type dueJobPager interface {
	ListDueJobsAfter(ctx context.Context, now time.Time, after *dueCursor, limit int) ([]CronJob, error)
}

// listDuePage returns this tick's page of due jobs and advances the cursor. A
// short page ends the cycle, so the next tick starts again from the head.
func (s *Scheduler) listDuePage(ctx context.Context, now time.Time) ([]CronJob, error) {
	pager, ok := s.store.(dueJobPager)
	if !ok {
		return s.store.ListDueJobs(ctx, now, dueJobsPerTick)
	}
	s.dueMu.Lock()
	defer s.dueMu.Unlock()
	jobs, err := pager.ListDueJobsAfter(ctx, now, s.cursor, dueJobsPerTick)
	if err != nil {
		return nil, err
	}
	if len(jobs) == 0 && s.cursor != nil {
		// The queue ended exactly on a page boundary: restart from the head now.
		s.cursor = nil
		if jobs, err = pager.ListDueJobsAfter(ctx, now, nil, dueJobsPerTick); err != nil {
			return nil, err
		}
	}
	s.advanceCursor(jobs)
	return jobs, nil
}

// advanceCursor keeps the position after a full page and restarts after a short one.
func (s *Scheduler) advanceCursor(jobs []CronJob) {
	if len(jobs) < dueJobsPerTick || jobs[len(jobs)-1].NextRunAt == nil {
		s.cursor = nil
		return
	}
	last := jobs[len(jobs)-1]
	s.cursor = &dueCursor{nextRunAt: *last.NextRunAt, jobID: last.ID}
}
