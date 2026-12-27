package cron

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestCreateRejectsUnsafeExplicitCwd(t *testing.T) {
	svc := NewService(newTestCronStore(t), nil)
	for _, tc := range []struct{ name, cwd string }{
		{"relative", "projects/aurelia"},
		{"dot-dot segment", "/work/../etc"},
		{"control character", "/work/a\x01b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.AddRecurringJob(context.Background(), "100", -1001, 0, "0 9 * * *", "revisar emails", tc.cwd, "UTC", CapabilityGrant{})
			if err == nil || !strings.Contains(err.Error(), "cwd") {
				t.Fatalf("err = %v, want a cwd rejection", err)
			}
		})
	}
}

func TestCreateAcceptsAbsoluteOrNoCwd(t *testing.T) {
	svc := NewService(newTestCronStore(t), nil)
	for _, cwd := range []string{"/work/proj", ""} {
		if _, err := svc.AddRecurringJob(context.Background(), "100", -1001, 0, "0 9 * * *", "revisar emails", cwd, "UTC", CapabilityGrant{}); err != nil {
			t.Fatalf("cwd %q: %v", cwd, err)
		}
	}
}

// Startup-registered jobs use the non-card creation API: stored pending, never queued for a card.
func TestNonCardCreationQueuesNoActivationCard(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	svc := NewService(store, nil)
	id, err := svc.AddRecurringJob(ctx, "100", -1001, 0, "0 9 * * *", "revisar emails", "", "UTC", CapabilityGrant{})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := store.GetJob(ctx, id)
	if err != nil || stored == nil {
		t.Fatalf("job %s not stored: %v", id, err)
	}
	if stored.Active != true {
		t.Fatal("test precondition: a new job is enabled but unapproved")
	}
	var approvals int
	if err := store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM cron_job_approvals WHERE job_id = ?`, id).Scan(&approvals); err != nil {
		t.Fatal(err)
	}
	if approvals != 0 {
		t.Fatalf("non-card creation recorded %d approvals, want 0", approvals)
	}
	cards, err := store.ListDueActivationCards(ctx, time.Now().Add(400*24*time.Hour), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 0 {
		t.Fatalf("non-card creation queued %d activation cards, want 0", len(cards))
	}
}
