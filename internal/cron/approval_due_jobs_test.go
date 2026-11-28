package cron

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestUnapprovedJobsDoNotStarveApprovedDueJobs(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	now := time.Now().UTC().Truncate(time.Second)
	due := now.Add(-time.Minute)
	for i := 0; i < 51; i++ {
		job := CronJob{ID: fmt.Sprintf("pending-%02d", i), OwnerUserID: "123", Prompt: "report",
			ScheduleType: "once", RunAt: &due, NextRunAt: &due, Active: true}
		if err := store.CreateJob(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	job := CronJob{ID: "approved", OwnerUserID: "123", Prompt: "approved report",
		ScheduleType: "once", RunAt: &due, NextRunAt: &due, Active: true}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	fingerprint, err := approvalFingerprint(job)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.saveApproval(ctx, job.ID, job.OwnerUserID, fingerprint, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	jobs, err := store.ListDueJobs(ctx, now, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].ID != job.ID {
		t.Fatalf("due jobs = %+v, want only approved job", jobs)
	}
}
