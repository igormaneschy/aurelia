package cron

import (
	"context"
	"errors"
	"testing"
)

// TestService_AddOnceJob_RejectsPastRunAt covers the "future schedule"
// creation rule for every path that goes through the service: a one-shot at
// or before the clock could never run (approval refuses at and after RunAt),
// so it is rejected instead of stored as a dead job.
func TestService_AddOnceJob_RejectsPastRunAt(t *testing.T) {
	t.Parallel()

	service := newTestCronService(t) // clock pinned to 2026-03-12T10:00Z
	ctx := context.Background()

	for _, ts := range []string{"2026-03-12T09:00:00Z", "2026-03-12T10:00:00Z"} {
		_, err := service.AddOnceJob(ctx, "user-1", 100, 0, ts, "report", "", CapabilityGrant{})
		if !errors.Is(err, ErrOneShotRunAtInPast) {
			t.Errorf("AddOnceJob(%s) error = %v, want %v", ts, err, ErrOneShotRunAtInPast)
		}
	}
	jobs, err := service.store.ListJobsByOwner(ctx, "user-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 0 {
		t.Fatalf("rejected one-shots were stored: %d", len(jobs))
	}

	// One second after the clock is in the future and stays valid.
	if _, err := service.AddOnceJob(ctx, "user-1", 100, 0, "2026-03-12T10:00:01Z", "report", "", CapabilityGrant{}); err != nil {
		t.Fatalf("future AddOnceJob error = %v", err)
	}
}
