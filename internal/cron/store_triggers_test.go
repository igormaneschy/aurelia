package cron

import (
	"context"
	"database/sql"
	"path/filepath"
	"sync"
	"testing"
)

// openConcurrently opens one database from two stores at the same time.
func openConcurrently(t *testing.T, dbPath string) []*SQLiteCronStore {
	t.Helper()
	var wg sync.WaitGroup
	stores := make([]*SQLiteCronStore, 2)
	errs := make([]error, 2)
	for i := range stores {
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
	return stores
}

func triggerRowID(t *testing.T, db *sql.DB, name string) int64 {
	t.Helper()
	var rowid int64
	if err := db.QueryRow("SELECT rowid FROM sqlite_master WHERE type = 'trigger' AND name = ?", name).Scan(&rowid); err != nil {
		t.Fatalf("read trigger %s: %v", name, err)
	}
	return rowid
}

func approvalCount(t *testing.T, db *sql.DB, jobID string) int {
	t.Helper()
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM cron_job_approvals WHERE job_id = ?", jobID).Scan(&n); err != nil {
		t.Fatalf("count approvals: %v", err)
	}
	return n
}

func insertApproval(t *testing.T, db *sql.DB, jobID string) {
	t.Helper()
	if _, err := db.Exec("INSERT INTO cron_job_approvals (job_id, owner_user_id, definition_hash, policy_hash) VALUES (?, ?, ?, ?)", jobID, "123", "hash", "policy"); err != nil {
		t.Fatal(err)
	}
}

func TestUnchangedDatabaseKeepsItsTriggerRows(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cron.db")
	first, err := NewSQLiteCronStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	before := map[string]int64{
		invalidatesTrigger:              triggerRowID(t, first.db, invalidatesTrigger),
		revisionTrigger:                 triggerRowID(t, first.db, revisionTrigger),
		"cron_review_version_on_change": triggerRowID(t, first.db, "cron_review_version_on_change"),
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := NewSQLiteCronStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	for name, rowid := range before {
		if got := triggerRowID(t, second.db, name); got != rowid {
			t.Fatalf("trigger %s was rewritten on an unchanged database: rowid %d -> %d", name, rowid, got)
		}
	}
}

func TestDefinitionEditRemovesApprovalAfterConcurrentOpen(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "cron.db")
	setup, err := NewSQLiteCronStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	job := CronJob{ID: "edit-job", OwnerUserID: "123", TargetChatID: 123, Cwd: t.TempDir(),
		ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "original"}
	if err := setup.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	insertApproval(t, setup.db, job.ID)
	if err := setup.Close(); err != nil {
		t.Fatal(err)
	}
	stores := openConcurrently(t, dbPath)
	defer stores[0].Close()
	defer stores[1].Close()
	job.Prompt = "edited"
	if err := stores[0].UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if n := approvalCount(t, stores[1].db, job.ID); n != 0 {
		t.Fatalf("definition edit left %d approval row(s) after a concurrent open", n)
	}
}

func TestStaleTriggerBodyIsReplacedOnConcurrentOpen(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "cron.db")
	setup, err := NewSQLiteCronStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	job := CronJob{ID: "stale-job", OwnerUserID: "123", TargetChatID: 123, Cwd: t.TempDir(),
		ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "original"}
	if err := setup.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	insertApproval(t, setup.db, job.ID)
	// An older body that no longer invalidates approvals.
	if _, err := setup.db.Exec("DROP TRIGGER " + invalidatesTrigger); err != nil {
		t.Fatal(err)
	}
	if _, err := setup.db.Exec("CREATE TRIGGER " + invalidatesTrigger + " AFTER UPDATE ON cron_jobs BEGIN SELECT 1; END"); err != nil {
		t.Fatal(err)
	}
	if err := setup.Close(); err != nil {
		t.Fatal(err)
	}
	stores := openConcurrently(t, dbPath)
	defer stores[0].Close()
	defer stores[1].Close()
	job.Prompt = "edited"
	if err := stores[0].UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if n := approvalCount(t, stores[1].db, job.ID); n != 0 {
		t.Fatalf("stale trigger body was not replaced: %d approval row(s) survived an edit", n)
	}
}

func reviewRevision(t *testing.T, db *sql.DB, jobID string) int64 {
	t.Helper()
	var revision int64
	if err := db.QueryRow("SELECT revision FROM cron_job_review_versions WHERE job_id = ?", jobID).Scan(&revision); err != nil {
		t.Fatalf("read review revision: %v", err)
	}
	return revision
}

func TestDefinitionChangeBumpsReviewVersionAfterConcurrentOpen(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "cron.db")
	setup, err := NewSQLiteCronStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	job := CronJob{ID: "review-job", OwnerUserID: "123", TargetChatID: 123, Cwd: t.TempDir(),
		ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "original"}
	if err := setup.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := setup.Close(); err != nil {
		t.Fatal(err)
	}
	stores := openConcurrently(t, dbPath)
	defer stores[0].Close()
	defer stores[1].Close()
	before := reviewRevision(t, stores[1].db, job.ID)
	job.Prompt = "edited"
	if err := stores[0].UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if after := reviewRevision(t, stores[1].db, job.ID); after <= before {
		t.Fatalf("definition edit did not bump the review version: %d -> %d", before, after)
	}
}

func TestStaleReviewTriggerBodyIsReplacedOnConcurrentOpen(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "cron.db")
	setup, err := NewSQLiteCronStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	job := CronJob{ID: "stale-review", OwnerUserID: "123", TargetChatID: 123, Cwd: t.TempDir(),
		ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "original"}
	if err := setup.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if _, err := setup.db.Exec("DROP TRIGGER cron_review_version_on_change"); err != nil {
		t.Fatal(err)
	}
	if _, err := setup.db.Exec("CREATE TRIGGER cron_review_version_on_change AFTER UPDATE ON cron_jobs BEGIN SELECT 1; END"); err != nil {
		t.Fatal(err)
	}
	if err := setup.Close(); err != nil {
		t.Fatal(err)
	}
	stores := openConcurrently(t, dbPath)
	defer stores[0].Close()
	defer stores[1].Close()
	before := reviewRevision(t, stores[1].db, job.ID)
	job.Prompt = "edited"
	if err := stores[0].UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if after := reviewRevision(t, stores[1].db, job.ID); after <= before {
		t.Fatalf("stale review trigger body was not replaced: %d -> %d", before, after)
	}
}
