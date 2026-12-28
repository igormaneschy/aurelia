package cron

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestListDueJobsAfterPagesAcrossTiesWithoutRepeatOrGap(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	now := time.Now().UTC().Round(0)
	same := now.Add(-time.Hour)
	times := []time.Time{same, same, same.Add(-time.Minute), now.Add(-2 * time.Hour), same}
	for i, at := range times {
		id := fmt.Sprintf("due-%d", i)
		next := at
		job := CronJob{ID: id, OwnerUserID: "123", TargetChatID: 123, ScheduleType: "cron",
			CronExpr: "0 9 * * *", Prompt: "p", Active: true, NextRunAt: &next}
		if err := store.CreateJob(ctx, job); err != nil {
			t.Fatal(err)
		}
		stored, err := store.GetJob(ctx, id)
		if err != nil || stored == nil {
			t.Fatalf("GetJob(%s) error = %v", id, err)
		}
		definition, err := approvalFingerprint(*stored)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.saveApproval(ctx, id, "123", definition, strings.Repeat("a", 64)); err != nil {
			t.Fatal(err)
		}
	}

	want := []string{"due-3", "due-2", "due-0", "due-1", "due-4"}
	var got []string
	var after *dueCursor
	for {
		page, err := store.ListDueJobsAfter(ctx, now, after, 2)
		if err != nil {
			t.Fatalf("ListDueJobsAfter() error = %v", err)
		}
		for _, job := range page {
			got = append(got, job.ID)
		}
		if len(page) < 2 {
			break
		}
		last := page[len(page)-1]
		after = &dueCursor{nextRunAt: *last.NextRunAt, jobID: last.ID}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("paged order = %v, want %v", got, want)
	}
}
