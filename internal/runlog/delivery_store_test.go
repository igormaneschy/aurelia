package runlog

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/pkg/idgen"
)

func TestSQLiteStore_DeliveryStatePersistsAcrossRestart(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "delivery.db")
	first, err := NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	ctx := context.Background()
	runID := idgen.New()
	if err := first.Start(ctx, RunRecord{
		RunID:     runID,
		ChatID:    42,
		ThreadID:  7,
		UserID:    100,
		RequestID: "req-delivery",
		Prompt:    "test",
		StartedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("Start: %v", err)
	}

	agg := CompletionAggregates{
		DeliveryState:     DeliveryStatePartial,
		DeliveryConfirmed: 1,
		DeliveryReason:    "network_error",
	}
	if err := first.CompleteWithAggregates(ctx, runID, RunCompleted, "generated answer", "", "", agg); err != nil {
		t.Fatalf("CompleteWithAggregates: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	second, err := NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("reopen NewSQLiteStore: %v", err)
	}
	defer second.Close()

	got, err := second.GetRun(ctx, runID)
	if err != nil || got == nil {
		t.Fatalf("GetRun: %v (nil=%v)", err, got == nil)
	}
	if got.Status != RunCompleted {
		t.Fatalf("status = %q, want completed (generation persists independently)", got.Status)
	}
	if got.DeliveryState != DeliveryStatePartial || got.DeliveryConfirmed != 1 || got.DeliveryReason != "network_error" {
		t.Fatalf("delivery = state=%q confirmed=%d reason=%q, want partial/1/network_error",
			got.DeliveryState, got.DeliveryConfirmed, got.DeliveryReason)
	}

	latest, err := second.LatestForUser(ctx, 42, 7, 100)
	if err != nil || latest == nil {
		t.Fatalf("LatestForUser: %v (nil=%v)", err, latest == nil)
	}
	if latest.DeliveryState != DeliveryStatePartial || latest.DeliveryConfirmed != 1 {
		t.Fatalf("LatestForUser delivery = %q/%d, want partial/1", latest.DeliveryState, latest.DeliveryConfirmed)
	}

	// Update path stays distinguishable too.
	uncertain := DeliveryStateUncertain
	confirmed := 2
	reason := "uncertain_timeout"
	if err := second.Update(ctx, RunUpdate{
		RunID:             runID,
		DeliveryState:     &uncertain,
		DeliveryConfirmed: &confirmed,
		DeliveryReason:    &reason,
	}); err != nil {
		t.Fatalf("Update delivery: %v", err)
	}
	updated, err := second.GetRun(ctx, runID)
	if err != nil || updated == nil {
		t.Fatalf("GetRun updated: %v", err)
	}
	if updated.DeliveryState != DeliveryStateUncertain || updated.DeliveryConfirmed != 2 || updated.DeliveryReason != "uncertain_timeout" {
		t.Fatalf("updated delivery = state=%q confirmed=%d reason=%q, want uncertain/2/uncertain_timeout",
			updated.DeliveryState, updated.DeliveryConfirmed, updated.DeliveryReason)
	}
}
