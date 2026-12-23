package cron

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/agents"
)

func newTestCronRuntime() *BridgeCronRuntime {
	return NewBridgeCronRuntime(nil, &fakeRegistry{agents: map[string]*agents.Agent{}}, &fakePersona{prompt: "base"}, "", "")
}

func newTestApprovalReviews(t *testing.T, store *SQLiteCronStore) *ApprovalReviews {
	t.Helper()
	return NewApprovalReviews(store, newTestCronRuntime(), staticClock{now: time.Now()})
}

func testActivationJob(id string) CronJob {
	return CronJob{ID: id, OwnerUserID: "1", TargetChatID: 1, ScheduleType: "cron",
		CronExpr: "0 9 * * *", Prompt: "report", Active: true}
}

func countActivationCards(t *testing.T, store *SQLiteCronStore, jobID string) int {
	t.Helper()
	var count int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM cron_activation_cards WHERE job_id = ?`, jobID).Scan(&count); err != nil {
		t.Fatalf("count activation cards: %v", err)
	}
	return count
}

func TestActivationCardMigrationLeavesExistingJobsUnqueued(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "cron.db")
	store, err := NewSQLiteCronStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	pending := testActivationJob("mig-pending")
	approved := testActivationJob("mig-approved")
	for _, job := range []CronJob{pending, approved} {
		if err := store.CreateJob(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	definitionHash, err := approvalFingerprint(approved)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.saveApproval(ctx, approved.ID, approved.OwnerUserID, definitionHash, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}

	// Simulate a database from before the outbox: drop the table and the
	// migration marker, then reopen so the migration runs against it.
	if _, err := store.db.Exec(`DROP TABLE cron_activation_cards`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`DELETE FROM cron_schema_migrations WHERE version = 2`); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := NewSQLiteCronStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })

	storedPending, err := reopened.GetJob(ctx, pending.ID)
	if err != nil || storedPending == nil {
		t.Fatalf("pending job unavailable after migration: %v", err)
	}
	storedApproved, err := reopened.GetJob(ctx, approved.ID)
	if err != nil || storedApproved == nil {
		t.Fatalf("approved job unavailable after migration: %v", err)
	}
	if storedApproved.ApprovalRecorded != true {
		t.Fatal("migration erased an existing approval")
	}
	if storedPending.ApprovalRecorded {
		t.Fatal("pending job became approved")
	}
	// Neither job gets a row: the outbox arrives empty.
	cards, err := reopened.ListDueActivationCards(ctx, time.Now().UTC(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 0 {
		t.Fatalf("migration queued %d cards for pre-existing jobs", len(cards))
	}
	if count := countActivationCards(t, reopened, pending.ID); count != 0 {
		t.Fatalf("pending job has %d outbox rows", count)
	}
	if count := countActivationCards(t, reopened, approved.ID); count != 0 {
		t.Fatalf("approved job has %d outbox rows", count)
	}
}

func TestActivationCardMigrationConcurrentOpen(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cron.db")
	setup, err := NewSQLiteCronStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	// Roll the database back to its pre-v2 state: no outbox table, no marker.
	if _, err := setup.db.Exec(`DROP TABLE cron_activation_cards`); err != nil {
		t.Fatal(err)
	}
	if _, err := setup.db.Exec(`DELETE FROM cron_schema_migrations WHERE version = 2`); err != nil {
		t.Fatal(err)
	}
	if err := setup.Close(); err != nil {
		t.Fatal(err)
	}

	// Two processes opening the same pre-v2 database must both succeed: the
	// versioned marker makes the migration run exactly once.
	var wg sync.WaitGroup
	stores := make([]*SQLiteCronStore, 2)
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			stores[i], errs[i] = NewSQLiteCronStore(dbPath)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent open %d: %v", i, err)
		}
	}
	defer func() {
		for _, store := range stores {
			if store != nil {
				_ = store.Close()
			}
		}
	}()

	witness := stores[0]
	var tables int
	if err := witness.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'cron_activation_cards'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 1 {
		t.Fatalf("cron_activation_cards tables = %d, want 1", tables)
	}
	var markers int
	if err := witness.db.QueryRow(`SELECT COUNT(*) FROM cron_schema_migrations WHERE version = 2`).Scan(&markers); err != nil {
		t.Fatal(err)
	}
	if markers != 1 {
		t.Fatalf("migration markers = %d, want 1", markers)
	}
}

func TestCreateJobWithActivationCardIsAtomic(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	if _, err := store.db.Exec(`CREATE TRIGGER fail_activation_card BEFORE INSERT ON cron_activation_cards
		BEGIN SELECT RAISE(ABORT, 'card insert blocked'); END`); err != nil {
		t.Fatal(err)
	}

	job := testActivationJob("atomic-job")
	if err := store.CreateJobWithActivationCard(ctx, job); err == nil {
		t.Fatal("job+card insert succeeded with the outbox insert blocked")
	}
	stored, err := store.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored != nil {
		t.Fatal("job survived a rollback of its transaction")
	}
	if count := countActivationCards(t, store, job.ID); count != 0 {
		t.Fatalf("outbox rows after rollback = %d, want 0", count)
	}

	// With the blocker gone, the same job can be created with its card.
	if _, err := store.db.Exec(`DROP TRIGGER fail_activation_card`); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateJobWithActivationCard(ctx, job); err != nil {
		t.Fatal(err)
	}
	if count := countActivationCards(t, store, job.ID); count != 1 {
		t.Fatalf("outbox rows after retry = %d, want 1", count)
	}
}

func TestNonCLIJobCreationAddsNoActivationCard(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	svc := NewService(store, nil)

	// Startup registration path.
	if _, err := svc.CreateJob(ctx, testActivationJob("startup-job")); err != nil {
		t.Fatal(err)
	}
	// Telegram creation paths.
	runAt := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	if _, err := svc.AddRecurringJob(ctx, "1", 10, 5, "0 9 * * *", "report", "", "", CapabilityGrant{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddOnceJob(ctx, "1", 10, 5, runAt, "report", "", CapabilityGrant{}); err != nil {
		t.Fatal(err)
	}
	// Direct store creation.
	if err := store.CreateJob(ctx, testActivationJob("direct-job")); err != nil {
		t.Fatal(err)
	}

	var total int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM cron_activation_cards`).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != 0 {
		t.Fatalf("non-CLI creation queued %d activation cards", total)
	}
}

func TestCreateJobWithActivationCardRequiresCardCapableStore(t *testing.T) {
	svc := NewService(&fakeCronStore{}, nil)
	if _, err := svc.CreateJobWithActivationCard(context.Background(), testActivationJob("no-queue")); err == nil {
		t.Fatal("a store without card capability silently accepted a card job")
	}
}

func TestCardQueuedJobStaysUnapprovedAndUndue(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	runAt := time.Now().UTC().Add(-time.Hour)
	job := CronJob{ID: "cli-card", OwnerUserID: "7", TargetChatID: 7, TargetThreadID: 12,
		ScheduleType: "once", RunAt: &runAt, NextRunAt: &runAt, Prompt: "report", Active: true}
	if err := store.CreateJobWithActivationCard(ctx, job); err != nil {
		t.Fatal(err)
	}

	stored, err := store.GetJob(ctx, job.ID)
	if err != nil || stored == nil {
		t.Fatalf("job unavailable: %v", err)
	}
	if stored.ApprovalRecorded {
		t.Fatal("card-queued job started approved")
	}
	due, err := store.ListDueJobs(ctx, time.Now().UTC(), 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range due {
		if j.ID == job.ID {
			t.Fatal("unapproved card-queued job entered the due queue")
		}
	}
	cards, err := store.ListDueActivationCards(ctx, time.Now().UTC(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 1 || cards[0].JobID != job.ID {
		t.Fatalf("due cards = %v, want exactly one for %s", cards, job.ID)
	}
}

func TestActivationCardRetiredByDeleteAndApproval(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	deleted := testActivationJob("card-delete")
	approved := testActivationJob("card-approve")
	for _, job := range []CronJob{deleted, approved} {
		if err := store.CreateJobWithActivationCard(ctx, job); err != nil {
			t.Fatal(err)
		}
	}

	if err := store.DeleteJob(ctx, deleted.ID); err != nil {
		t.Fatal(err)
	}
	if count := countActivationCards(t, store, deleted.ID); count != 0 {
		t.Fatalf("deleted job left %d outbox rows", count)
	}

	definitionHash, err := approvalFingerprint(approved)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.saveApproval(ctx, approved.ID, approved.OwnerUserID, definitionHash, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	if count := countActivationCards(t, store, approved.ID); count != 0 {
		t.Fatalf("approved job left %d outbox rows", count)
	}
}

func TestActivationCardRetryBound(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	job := testActivationJob("card-retry")
	if err := store.CreateJobWithActivationCard(ctx, job); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()

	// One failure backs the card off; it is due again once the delay elapses.
	if err := store.RecordActivationCardAttempt(ctx, job.ID, now); err != nil {
		t.Fatal(err)
	}
	if cards, err := store.ListDueActivationCards(ctx, now.Add(30*time.Second), 10); err != nil {
		t.Fatal(err)
	} else if len(cards) != 0 {
		t.Fatal("card is due again before its backoff elapsed")
	}
	if cards, err := store.ListDueActivationCards(ctx, now.Add(2*time.Minute), 10); err != nil {
		t.Fatal(err)
	} else if len(cards) != 1 {
		t.Fatal("card did not return to the due queue after its backoff")
	}

	// Exhaust the bounded retries: the row leaves the due queue for good and
	// recording further attempts is refused.
	for i := 1; i < MaxActivationCardAttempts; i++ {
		if err := store.RecordActivationCardAttempt(ctx, job.ID, now); err != nil {
			t.Fatal(err)
		}
	}
	far := now.Add(24 * time.Hour)
	if cards, err := store.ListDueActivationCards(ctx, far, 10); err != nil {
		t.Fatal(err)
	} else if len(cards) != 0 {
		t.Fatal("exhausted card is still due")
	}
	if err := store.RecordActivationCardAttempt(ctx, job.ID, far); err == nil {
		t.Fatal("recorded an attempt past the retry bound")
	}
}

func TestMarkActivationCardSentLeavesDueQueue(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	job := testActivationJob("card-sent")
	if err := store.CreateJobWithActivationCard(ctx, job); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if cards, err := store.ListDueActivationCards(ctx, now, 10); err != nil {
		t.Fatal(err)
	} else if len(cards) != 1 {
		t.Fatal("new card is not due")
	}

	if err := store.MarkActivationCardSent(ctx, job.ID, now); err != nil {
		t.Fatal(err)
	}
	if cards, err := store.ListDueActivationCards(ctx, now.Add(time.Hour), 10); err != nil {
		t.Fatal(err)
	} else if len(cards) != 0 {
		t.Fatal("sent card is still due")
	}
	// A second mark is a harmless no-op for a duplicate dispatcher poll.
	if err := store.MarkActivationCardSent(ctx, job.ID, now); err != nil {
		t.Fatalf("second mark failed: %v", err)
	}
}

func TestRecordActivationCardAttemptNoopsForRetiredCard(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	now := time.Now().UTC()

	// A job that never had a card records nothing.
	if err := store.RecordActivationCardAttempt(ctx, "missing-job", now); err != nil {
		t.Fatalf("record attempt for a cardless job: %v", err)
	}

	// A sent card is retired: the record is a no-op and the row is untouched.
	sent := testActivationJob("card-retired")
	if err := store.CreateJobWithActivationCard(ctx, sent); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkActivationCardSent(ctx, sent.ID, now); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordActivationCardAttempt(ctx, sent.ID, now); err != nil {
		t.Fatalf("record attempt for a sent card: %v", err)
	}
	assertCardAttempts(t, store, sent.ID, 0)

	// A deleted job's card is gone with it.
	deleted := testActivationJob("card-deleted")
	if err := store.CreateJobWithActivationCard(ctx, deleted); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteJob(ctx, deleted.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordActivationCardAttempt(ctx, deleted.ID, now); err != nil {
		t.Fatalf("record attempt for a deleted job: %v", err)
	}
}

func assertCardAttempts(t *testing.T, store *SQLiteCronStore, jobID string, want int) {
	t.Helper()
	var attempts int
	if err := store.db.QueryRow(`SELECT attempts FROM cron_activation_cards WHERE job_id = ?`, jobID).Scan(&attempts); err != nil {
		t.Fatalf("read attempts: %v", err)
	}
	if attempts != want {
		t.Fatalf("attempts = %d, want %d", attempts, want)
	}
}

func TestUpdateJobDeliveryTargetInvalidatesDigestAndRejectsNonPending(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	job := testActivationJob("card-target")
	if err := store.CreateJobWithActivationCard(ctx, job); err != nil {
		t.Fatal(err)
	}
	reviews := newTestApprovalReviews(t, store)
	before, err := reviews.ReviewDigest(ctx, job.ID, job.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}

	if err := store.UpdateJobDeliveryTarget(ctx, job.OwnerUserID, job.ID, 99, 3); err != nil {
		t.Fatal(err)
	}
	stored, err := store.GetJob(ctx, job.ID)
	if err != nil || stored == nil {
		t.Fatalf("job unavailable: %v", err)
	}
	if stored.TargetChatID != 99 || stored.TargetThreadID != 3 {
		t.Fatalf("delivery target = (%d, %d), want (99, 3)", stored.TargetChatID, stored.TargetThreadID)
	}
	after, err := reviews.ReviewDigest(ctx, job.ID, job.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Digest == before.Digest {
		t.Fatal("digest survived a delivery target change")
	}

	// Another owner cannot move the target.
	other := testActivationJob("card-target-other")
	if err := store.CreateJobWithActivationCard(ctx, other); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateJobDeliveryTarget(ctx, "2", other.ID, 5, 1); err == nil {
		t.Fatal("another owner updated the delivery target")
	}

	// An approved job is rejected: its approval must survive untouched.
	definitionHash, err := approvalFingerprint(*stored)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.saveApproval(ctx, stored.ID, stored.OwnerUserID, definitionHash, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateJobDeliveryTarget(ctx, stored.OwnerUserID, stored.ID, 77, 9); err == nil {
		t.Fatal("delivery target of an approved job was updated")
	}
	reloaded, err := store.GetJob(ctx, stored.ID)
	if err != nil || reloaded == nil {
		t.Fatalf("job unavailable: %v", err)
	}
	if !reloaded.ApprovalRecorded {
		t.Fatal("rejected target update revoked the approval")
	}
	if reloaded.TargetChatID != 99 || reloaded.TargetThreadID != 3 {
		t.Fatal("rejected target update changed the stored target")
	}
}
