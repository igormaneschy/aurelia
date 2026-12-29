package cron

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// recordingNoticeSender records every notice and returns scripted errors in order.
type recordingNoticeSender struct {
	notices []ApprovalNotice
	errs    []error
}

func (s *recordingNoticeSender) SendApprovalNotice(_ context.Context, n ApprovalNotice) error {
	s.notices = append(s.notices, n)
	if len(s.errs) > 0 {
		err := s.errs[0]
		s.errs = s.errs[1:]
		return err
	}
	return nil
}

var noticeNow = time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)

func noticeDispatcher(f *approvedCwdFixture, sender ApprovalNoticeSender, clock *stepClock) *ApprovalNoticeDispatcher {
	return NewApprovalNoticeDispatcher(f.store, sender, fakeCardPolicy{owners: map[int64]bool{123: true}}, clock)
}

// dueRecurringJob is an owner-123 recurring job whose occurrence is due at noticeNow.
func dueRecurringJob(id, cwd string) CronJob {
	due := noticeNow.Add(-time.Minute)
	return CronJob{ID: id, Cwd: cwd, ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "report", NextRunAt: &due}
}

// changePrompt makes the approved definition stale; the approval row stays.
func changePrompt(t *testing.T, f *approvedCwdFixture, prompt string) {
	t.Helper()
	if _, err := f.store.db.Exec(`UPDATE cron_jobs SET prompt = ? WHERE id = ?`, prompt, f.job.ID); err != nil {
		t.Fatal(err)
	}
}

func makeDue(t *testing.T, f *approvedCwdFixture, at time.Time) {
	t.Helper()
	if _, err := f.store.db.Exec(`UPDATE cron_jobs SET next_run_at = ? WHERE id = ?`, at.UTC(), f.job.ID); err != nil {
		t.Fatal(err)
	}
}

func noticeRows(t *testing.T, f *approvedCwdFixture) int {
	t.Helper()
	var n int
	if err := f.store.db.QueryRow(`SELECT COUNT(*) FROM cron_approval_notices WHERE job_id = ?`, f.job.ID).Scan(&n); err != nil {
		t.Fatalf("count notices: %v", err)
	}
	return n
}

func runDueOnce(t *testing.T, f *approvedCwdFixture, now time.Time) {
	t.Helper()
	if _, err := newTestScheduler(t, f, now).RunDueJobs(context.Background()); err != nil {
		t.Fatalf("RunDueJobs() error = %v", err)
	}
}

func TestApprovalNoticeOneNoticePerInvalidationAcrossTicks(t *testing.T) {
	ctx := context.Background()
	f := newApprovedCwdFixture(t, dueRecurringJob("job-notice-ticks", t.TempDir()), nil)
	changePrompt(t, f, "changed prompt")
	for i := 0; i < 3; i++ {
		runDueOnce(t, f, noticeNow)
	}
	if n := len(f.executionRows(t)); n != 0 {
		t.Fatalf("stale approval ran %d times, want 0", n)
	}
	sender := &recordingNoticeSender{}
	d := noticeDispatcher(f, sender, &stepClock{now: noticeNow})
	for i := 0; i < 3; i++ {
		if err := d.PollOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(sender.notices) != 1 {
		t.Fatalf("notices = %d over three ticks, want 1", len(sender.notices))
	}
}

func TestApprovalNoticeSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	f := newApprovedCwdFixture(t, dueRecurringJob("job-notice-restart", t.TempDir()), nil)
	changePrompt(t, f, "changed prompt")
	runDueOnce(t, f, noticeNow)
	before := &recordingNoticeSender{}
	if err := noticeDispatcher(f, before, &stepClock{now: noticeNow}).PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(before.notices) != 1 {
		t.Fatalf("before restart: notices = %d, want 1", len(before.notices))
	}
	// A restart keeps only the database: a new dispatcher and scheduler share the same store.
	later := noticeNow.Add(time.Hour)
	makeDue(t, f, noticeNow.Add(-time.Minute))
	runDueOnce(t, f, later)
	after := &recordingNoticeSender{}
	if err := noticeDispatcher(f, after, &stepClock{now: later}).PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(after.notices) != 0 {
		t.Fatalf("after restart: notices = %d, want 0", len(after.notices))
	}
}

func TestApprovalNoticeReapprovalThenNewMismatchNotifiesAgain(t *testing.T) {
	ctx := context.Background()
	f := newApprovedCwdFixture(t, dueRecurringJob("job-notice-again", t.TempDir()), nil)
	changePrompt(t, f, "first change")
	runDueOnce(t, f, noticeNow)
	sender := &recordingNoticeSender{}
	d := noticeDispatcher(f, sender, &stepClock{now: noticeNow})
	if err := d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	f.job = f.reload(t, f.job.ID)
	f.approve(t)
	if n := noticeRows(t, f); n != 0 {
		t.Fatalf("re-approval kept %d notice rows, want 0", n)
	}
	makeDue(t, f, noticeNow.Add(-time.Minute))
	runDueOnce(t, f, noticeNow)
	if n := len(f.executionRows(t)); n != 1 {
		t.Fatalf("re-approved job executions = %d, want 1", n)
	}
	changePrompt(t, f, "second change")
	makeDue(t, f, noticeNow.Add(-time.Minute))
	runDueOnce(t, f, noticeNow)
	if err := d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sender.notices) != 2 {
		t.Fatalf("notices = %d after a second invalidation, want 2", len(sender.notices))
	}
}

func TestApprovalNoticeForRevokedCwdGrant(t *testing.T) {
	ctx := context.Background()
	cwd := t.TempDir()
	f := newApprovedCwdFixture(t, dueRecurringJob("job-notice-revoked", cwd), nil)
	useRealCwdCheck(f)
	restore := setAside(t, cwd)
	defer restore()
	runDueOnce(t, f, noticeNow)
	if f.grantRows(t) != 0 {
		t.Fatal("definitive cwd failure kept the grant")
	}
	sender := &recordingNoticeSender{}
	if err := noticeDispatcher(f, sender, &stepClock{now: noticeNow}).PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sender.notices) != 1 {
		t.Fatalf("revoked grant: notices = %d, want 1", len(sender.notices))
	}
}

func TestApprovalNoticeSkipsTransientCwdAndRowless(t *testing.T) {
	ctx := context.Background()
	t.Run("transient cwd", func(t *testing.T) {
		cwd := t.TempDir()
		f := newApprovedCwdFixture(t, dueRecurringJob("job-notice-transient", cwd), nil)
		f.checker.err = transientCwdErr(cwd)
		runDueOnce(t, f, noticeNow)
		if f.grantRows(t) != 1 {
			t.Fatal("transient cwd failure revoked the grant")
		}
		sender := &recordingNoticeSender{}
		if err := noticeDispatcher(f, sender, &stepClock{now: noticeNow}).PollOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if len(sender.notices) != 0 {
			t.Fatalf("transient cwd: notices = %d, want 0", len(sender.notices))
		}
	})
	t.Run("no approval row", func(t *testing.T) {
		// Never approved and owner-revoked both leave no row; the store cannot tell them
		// apart, and neither notifies.
		f := newApprovedCwdFixture(t, dueRecurringJob("job-notice-rowless", t.TempDir()), nil)
		if _, err := f.store.db.Exec(`DELETE FROM cron_job_approvals WHERE job_id = ?`, f.job.ID); err != nil {
			t.Fatal(err)
		}
		runDueOnce(t, f, noticeNow)
		sender := &recordingNoticeSender{}
		if err := noticeDispatcher(f, sender, &stepClock{now: noticeNow}).PollOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if len(sender.notices) != 0 {
			t.Fatalf("no approval row: notices = %d, want 0", len(sender.notices))
		}
	})
}

func TestApprovalNoticeFailedDeliveryRetriesWithBackoff(t *testing.T) {
	ctx := context.Background()
	f := newApprovedCwdFixture(t, dueRecurringJob("job-notice-retry", t.TempDir()), nil)
	other := dueRecurringJob("job-notice-other", t.TempDir())
	other.OwnerUserID, other.TargetChatID, other.Active = "123", 123, true
	if err := f.store.CreateJob(ctx, other); err != nil {
		t.Fatal(err)
	}
	f.job = f.reload(t, other.ID)
	f.approve(t)
	f.job = f.reload(t, "job-notice-retry")
	changePrompt(t, f, "changed prompt")

	sender := &recordingNoticeSender{errs: []error{errors.New("telegram unavailable")}}
	clock := &stepClock{now: noticeNow}
	d := noticeDispatcher(f, sender, clock)
	runDueOnce(t, f, noticeNow)
	otherRuns, err := f.store.ListExecutionsByJob(ctx, other.ID)
	if err != nil || len(otherRuns) != 1 {
		t.Fatalf("other due job executions = %d, err = %v; want 1 on time", len(otherRuns), err)
	}
	if err := d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sender.notices) != 1 {
		t.Fatalf("attempts inside backoff = %d, want 1", len(sender.notices))
	}
	clock.now = noticeNow.Add(time.Minute)
	if err := d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	clock.now = noticeNow.Add(2 * time.Minute)
	if err := d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sender.notices) != 2 {
		t.Fatalf("after backoff and success: notices = %d, want 2 (one retry, no duplicate)", len(sender.notices))
	}
}

// noticeWriteState captures what the notice write must not change.
func noticeWriteState(t *testing.T, f *approvedCwdFixture) string {
	t.Helper()
	var approval, revision, definitionRevision string
	if err := f.store.db.QueryRow(`SELECT definition_hash || '|' || policy_hash || '|' || approved_at FROM cron_job_approvals WHERE job_id = ?`, f.job.ID).Scan(&approval); err != nil {
		t.Fatalf("read approval: %v", err)
	}
	if err := f.store.db.QueryRow(`SELECT revision FROM cron_job_review_versions WHERE job_id = ?`, f.job.ID).Scan(&revision); err != nil {
		t.Fatalf("read review revision: %v", err)
	}
	if err := f.store.db.QueryRow(`SELECT definition_revision FROM cron_jobs WHERE id = ?`, f.job.ID).Scan(&definitionRevision); err != nil {
		t.Fatalf("read definition revision: %v", err)
	}
	stored := f.reload(t, f.job.ID)
	fingerprint, err := approvalFingerprint(stored)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join([]string{approval, revision, definitionRevision, fingerprint}, "\n")
}

func TestApprovalNoticeWriteLeavesApprovalsAndRevisionsIntact(t *testing.T) {
	ctx := context.Background()
	f := newApprovedCwdFixture(t, dueRecurringJob("job-notice-write", t.TempDir()), nil)
	before := noticeWriteState(t, f)
	if _, err := f.store.db.ExecContext(ctx, insertApprovalNoticeSQL, f.job.ID); err != nil {
		t.Fatal(err)
	}
	if after := noticeWriteState(t, f); after != before {
		t.Fatalf("notice write changed approval state:\nbefore %q\nafter  %q", before, after)
	}
	if n := noticeRows(t, f); n != 1 {
		t.Fatalf("notice rows = %d, want 1", n)
	}
}

func TestApprovalNoticeTextCarriesNoPromptPathOrConfig(t *testing.T) {
	recurring := CronJob{ID: "job-text-1", ScheduleType: "cron", CronExpr: "0 9 * * *",
		Prompt: "SEGREDO-PROMPT", Cwd: "/private/SEGREDO-PATH", MCPServers: []string{"server-a"}}
	text := approvalNoticeText(recurring, noticeNow)
	for _, leak := range []string{"SEGREDO", "/private", "server-a"} {
		if strings.Contains(text, leak) {
			t.Fatalf("notice leaks %q: %s", leak, text)
		}
	}
	if !strings.Contains(text, "job-text-1") || !strings.Contains(text, "Revisar") || !strings.Contains(text, "conversa privada") {
		t.Fatalf("recurring notice lacks the job id or the review path: %s", text)
	}
	passed := noticeNow.Add(-time.Hour)
	once := CronJob{ID: "job-text-2", ScheduleType: "once", RunAt: &passed, Prompt: "x"}
	text = approvalNoticeText(once, noticeNow)
	if !strings.Contains(text, "/cron once") || strings.Contains(text, "Revisar") {
		t.Fatalf("passed one-shot must say to recreate it: %s", text)
	}
	upcoming := noticeNow.Add(time.Hour)
	onceFuture := CronJob{ID: "job-text-3", ScheduleType: "once", RunAt: &upcoming, Prompt: "x"}
	if text = approvalNoticeText(onceFuture, noticeNow); !strings.Contains(text, "Revisar") {
		t.Fatalf("future one-shot keeps the review path: %s", text)
	}
}

func TestApprovalNoticeRecipientFollowsCardPolicy(t *testing.T) {
	policy := fakeCardPolicy{owners: map[int64]bool{123: true}, groups: map[int64]bool{-100: true}}
	job := CronJob{ID: "job-recipient", OwnerUserID: "123", TargetChatID: -100, TargetThreadID: 7}
	if dest := cardDestinationFor(policy, job, 123); dest.chatID != -100 || dest.threadID != 7 || dest.fallback {
		t.Fatalf("allowed group: got chat %d thread %d fallback %v", dest.chatID, dest.threadID, dest.fallback)
	}
	job.TargetChatID = -200
	if dest := cardDestinationFor(policy, job, 123); dest.chatID != 123 || !dest.fallback {
		t.Fatalf("disallowed group: got chat %d fallback %v, want owner private", dest.chatID, dest.fallback)
	}
	job.TargetChatID = 0
	if dest := cardDestinationFor(policy, job, 123); dest.chatID != 123 {
		t.Fatalf("no target: got chat %d, want owner private", dest.chatID)
	}
}

func TestApprovalNoticeForPolicyMismatch(t *testing.T) {
	ctx := context.Background()
	f := newApprovedCwdFixture(t, dueRecurringJob("job-notice-policy", t.TempDir()), nil)
	// A policy change leaves the approval row with an outdated policy hash.
	if _, err := f.store.db.Exec(`UPDATE cron_job_approvals SET policy_hash = ? WHERE job_id = ?`, strings.Repeat("a", 64), f.job.ID); err != nil {
		t.Fatal(err)
	}
	runDueOnce(t, f, noticeNow)
	if f.grantRows(t) != 0 {
		t.Fatal("outdated policy grant was not discarded")
	}
	sender := &recordingNoticeSender{}
	if err := noticeDispatcher(f, sender, &stepClock{now: noticeNow}).PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sender.notices) != 1 {
		t.Fatalf("policy mismatch: notices = %d, want 1", len(sender.notices))
	}
}

// An approval-era database has the older trigger body; opening it must upgrade the trigger so a
// definition change queues a notice.
func TestApprovalNoticeTriggerUpgradesOldDatabase(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "cron.db")
	store, err := NewSQLiteCronStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`DROP TRIGGER cron_job_definition_invalidates_approval`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`CREATE TRIGGER cron_job_definition_invalidates_approval AFTER UPDATE OF prompt ON cron_jobs
		WHEN OLD.prompt IS NOT NEW.prompt BEGIN DELETE FROM cron_job_approvals WHERE job_id = NEW.id; END`); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = NewSQLiteCronStore(path)
	if err != nil {
		t.Fatalf("reopen old database: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	job := CronJob{ID: "job-old-db", OwnerUserID: "123", TargetChatID: 123, Cwd: t.TempDir(),
		ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "report", Active: true}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	stored, err := store.GetJob(ctx, job.ID)
	if err != nil || stored == nil {
		t.Fatalf("GetJob() = %v, %v", stored, err)
	}
	definition, err := approvalFingerprint(*stored)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.saveApproval(ctx, job.ID, "123", definition, strings.Repeat("b", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`UPDATE cron_jobs SET prompt = 'changed' WHERE id = ?`, job.ID); err != nil {
		t.Fatal(err)
	}
	var notices int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM cron_approval_notices WHERE job_id = ?`, job.ID).Scan(&notices); err != nil {
		t.Fatal(err)
	}
	if notices != 1 {
		t.Fatalf("upgraded trigger queued %d notices, want 1", notices)
	}
}

// Item 6: a deferred recurring occurrence keeps its due time. Re-approving it hours later runs it once,
// at the next tick, and computes the next run from the finish time instead of replaying missed slots.
func TestOverdueRecurringJobRunsOnceAfterLateApproval(t *testing.T) {
	f := newApprovedCwdFixture(t, dueRecurringJob("job-notice-overdue", t.TempDir()), nil)
	overdue := noticeNow.Add(-3 * time.Hour)
	makeDue(t, f, overdue)
	if _, err := f.store.db.Exec(`DELETE FROM cron_job_approvals WHERE job_id = ?`, f.job.ID); err != nil {
		t.Fatal(err)
	}
	runDueOnce(t, f, noticeNow)
	if n := len(f.executionRows(t)); n != 0 {
		t.Fatalf("deferred occurrence ran %d times", n)
	}
	stored := f.reload(t, f.job.ID)
	if stored.NextRunAt == nil || !stored.NextRunAt.Equal(overdue) {
		t.Fatalf("deferral moved NextRunAt to %v, want %v", stored.NextRunAt, overdue)
	}
	f.job = stored
	f.approve(t)
	runDueOnce(t, f, noticeNow)
	runs := f.executionRows(t)
	if len(runs) != 1 {
		t.Fatalf("after late approval: executions = %d, want 1", len(runs))
	}
	after := f.reload(t, f.job.ID)
	if after.NextRunAt == nil || !after.NextRunAt.After(noticeNow) {
		t.Fatalf("next run after catch-up = %v, want after %v", after.NextRunAt, noticeNow)
	}
}

// groupDownSender rejects the group chat and accepts everything else.
type groupDownSender struct {
	chats   []int64
	threads []int
}

func (s *groupDownSender) SendApprovalNotice(_ context.Context, n ApprovalNotice) error {
	s.chats = append(s.chats, n.ChatID)
	s.threads = append(s.threads, n.ThreadID)
	if n.ChatID == -100 {
		return errors.New("group rejects messages")
	}
	return nil
}

// Five inactive jobs queued first must not block the active job's notice.
func TestApprovalNoticeInactiveJobsDoNotBlockActiveNotice(t *testing.T) {
	ctx := context.Background()
	f := newApprovedCwdFixture(t, dueRecurringJob("b-active-job", t.TempDir()), nil)
	for _, id := range []string{"a-inactive-1", "a-inactive-2", "a-inactive-3", "a-inactive-4", "a-inactive-5"} {
		job := dueRecurringJob(id, t.TempDir())
		job.OwnerUserID, job.TargetChatID, job.Active = "123", 123, false
		if err := f.store.CreateJob(ctx, job); err != nil {
			t.Fatal(err)
		}
		if _, err := f.store.db.ExecContext(ctx, insertApprovalNoticeSQL, id); err != nil {
			t.Fatal(err)
		}
	}
	changePrompt(t, f, "changed prompt")
	sender := &recordingNoticeSender{}
	if err := noticeDispatcher(f, sender, &stepClock{now: noticeNow}).PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sender.notices) != 1 || sender.notices[0].JobID != "b-active-job" {
		t.Fatalf("notices = %+v, want exactly the active job's notice", sender.notices)
	}
}

// An edit to a job whose run is still in the future must wait until the run is due.
func TestApprovalNoticeWaitsUntilJobIsDue(t *testing.T) {
	ctx := context.Background()
	job := dueRecurringJob("job-notice-future", t.TempDir())
	next := noticeNow.Add(time.Hour)
	job.NextRunAt = &next
	f := newApprovedCwdFixture(t, job, nil)
	changePrompt(t, f, "changed prompt")
	sender := &recordingNoticeSender{}
	if err := noticeDispatcher(f, sender, &stepClock{now: noticeNow}).PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sender.notices) != 0 {
		t.Fatalf("notice sent before the run was due: %d", len(sender.notices))
	}
	if err := noticeDispatcher(f, sender, &stepClock{now: next}).PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sender.notices) != 1 {
		t.Fatalf("notices after the run is due = %d, want 1", len(sender.notices))
	}
}

// Twelve failures must not give up; the retry waits at most one hour.
func TestApprovalNoticeRetriesWithoutGivingUp(t *testing.T) {
	ctx := context.Background()
	f := newApprovedCwdFixture(t, dueRecurringJob("job-notice-retry-long", t.TempDir()), nil)
	changePrompt(t, f, "changed prompt")
	sender := &recordingNoticeSender{}
	for i := 0; i < 12; i++ {
		sender.errs = append(sender.errs, errors.New("network down"))
	}
	clock := &stepClock{}
	d := noticeDispatcher(f, sender, clock)
	for i := 0; i < 12; i++ {
		clock.now = noticeNow.Add(time.Duration(i) * 2 * time.Hour)
		if err := d.PollOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	lastFailure := clock.now
	clock.now = lastFailure.Add(59 * time.Minute)
	if err := d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sender.notices) != 12 {
		t.Fatalf("attempt inside the one-hour cap: total = %d, want 12", len(sender.notices))
	}
	clock.now = lastFailure.Add(time.Hour)
	if err := d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sender.notices) != 13 {
		t.Fatalf("attempt at the cap = %d, want 13 (no give-up)", len(sender.notices))
	}
}

// A group that keeps rejecting gets the notice in the owner's private chat after three failures.
func TestApprovalNoticeFallsBackToOwnerAfterThreeGroupFailures(t *testing.T) {
	ctx := context.Background()
	f := newApprovedCwdFixture(t, dueRecurringJob("job-notice-group", t.TempDir()), nil)
	// The edit moves the job to a group; the trigger queues the notice for its approval.
	if _, err := f.store.db.Exec(`UPDATE cron_jobs SET target_chat_id = -100, target_thread_id = 7 WHERE id = ?`, f.job.ID); err != nil {
		t.Fatal(err)
	}
	sender := &groupDownSender{}
	clock := &stepClock{}
	d := NewApprovalNoticeDispatcher(f.store, sender, fakeCardPolicy{owners: map[int64]bool{123: true}, groups: map[int64]bool{-100: true}}, clock)
	for i := 0; i < 4; i++ {
		clock.now = noticeNow.Add(time.Duration(i) * 2 * time.Hour)
		if err := d.PollOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	want := []int64{-100, -100, -100, 123}
	if fmt.Sprint(sender.chats) != fmt.Sprint(want) {
		t.Fatalf("destinations = %v, want %v", sender.chats, want)
	}
}

// A job holds either an activation card (pending, no approval) or a notice (approved, then invalidated).
func TestApprovalNoticeAndActivationCardNeverForSameJob(t *testing.T) {
	ctx := context.Background()
	store := newTestCronStore(t)
	job := dueRecurringJob("job-card-excl", t.TempDir())
	job.OwnerUserID, job.TargetChatID, job.Active = "123", 123, true
	if err := store.CreateJobWithActivationCard(ctx, job); err != nil {
		t.Fatal(err)
	}
	count := func(table string) int {
		var n int
		if err := store.db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE job_id = ?`, job.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	edit := func(prompt string) {
		if _, err := store.db.Exec(`UPDATE cron_jobs SET prompt = ? WHERE id = ?`, prompt, job.ID); err != nil {
			t.Fatal(err)
		}
	}
	edit("changed-pending")
	if count("cron_activation_cards") != 1 || count("cron_approval_notices") != 0 {
		t.Fatalf("pending job: cards=%d notices=%d, want 1 and 0", count("cron_activation_cards"), count("cron_approval_notices"))
	}
	stored, err := store.GetJob(ctx, job.ID)
	if err != nil || stored == nil {
		t.Fatalf("GetJob() = %v, %v", stored, err)
	}
	definition, err := approvalFingerprint(*stored)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.saveApproval(ctx, job.ID, "123", definition, strings.Repeat("c", 64)); err != nil {
		t.Fatal(err)
	}
	if count("cron_activation_cards") != 0 {
		t.Fatal("approval kept the activation card")
	}
	edit("changed-approved")
	if count("cron_approval_notices") != 1 || count("cron_activation_cards") != 0 {
		t.Fatalf("approved then edited: notices=%d cards=%d, want 1 and 0", count("cron_approval_notices"), count("cron_activation_cards"))
	}
}

// F1: a failed notice insert must not undo the discard of a stale approval.
func TestApprovalNoticeFailedInsertKeepsDiscardedApprovalRemoved(t *testing.T) {
	ctx := context.Background()
	f := newApprovedCwdFixture(t, dueRecurringJob("job-f1-discard", t.TempDir()), nil)
	if _, err := f.store.db.Exec(`UPDATE cron_job_approvals SET policy_hash = ? WHERE job_id = ?`, strings.Repeat("a", 64), f.job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.db.Exec(`DROP TABLE cron_approval_notices`); err != nil {
		t.Fatal(err)
	}
	runDueOnce(t, f, noticeNow)
	if f.grantRows(t) != 0 {
		t.Fatal("failed notice insert kept the stale approval")
	}
	if n := len(f.executionRows(t)); n != 0 {
		t.Fatalf("stale approval ran %d times", n)
	}
	if ok, err := f.store.matchesApproval(ctx, f.reload(t, f.job.ID), f.policy); err != nil || ok {
		t.Fatalf("removed approval matches the old policy again: ok=%v err=%v", ok, err)
	}
}

// F1: the same guarantee for a definitive cwd revoke.
func TestApprovalNoticeFailedInsertKeepsRevokedApprovalRemoved(t *testing.T) {
	ctx := context.Background()
	cwd := t.TempDir()
	f := newApprovedCwdFixture(t, dueRecurringJob("job-f1-revoke", cwd), nil)
	useRealCwdCheck(f)
	restore := setAside(t, cwd)
	if _, err := f.store.db.Exec(`DROP TABLE cron_approval_notices`); err != nil {
		t.Fatal(err)
	}
	runDueOnce(t, f, noticeNow)
	if f.grantRows(t) != 0 {
		t.Fatal("failed notice insert kept the revoked grant")
	}
	if n := len(f.executionRows(t)); n != 0 {
		t.Fatalf("job ran %d times after revoke", n)
	}
	restore()
	if ok, err := f.store.matchesApproval(ctx, f.reload(t, f.job.ID), f.policy); err != nil || ok {
		t.Fatalf("revoked approval matches the old policy again: ok=%v err=%v", ok, err)
	}
}

// F1 trigger path: if the notice cannot be written, the edit aborts and the old definition keeps its approval.
func TestApprovalNoticeFailedInsertAbortsDefinitionEdit(t *testing.T) {
	f := newApprovedCwdFixture(t, dueRecurringJob("job-f1-trigger", t.TempDir()), nil)
	if _, err := f.store.db.Exec(`DROP TABLE cron_approval_notices`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.db.Exec(`UPDATE cron_jobs SET prompt = 'changed prompt' WHERE id = ?`, f.job.ID); err == nil {
		t.Fatal("edit succeeded without its notice")
	}
	if stored := f.reload(t, f.job.ID); stored.Prompt != "report" {
		t.Fatalf("aborted edit still changed the prompt to %q", stored.Prompt)
	}
	if f.grantRows(t) != 1 {
		t.Fatal("aborted edit removed the approval of the old definition")
	}
}

// F2: opening a database whose cwd backfill edits an approved legacy job must not fail on the notice table.
func TestApprovalNoticeLegacyCwdBackfillOpensStore(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "cron.db")
	store, err := NewSQLiteCronStore(path)
	if err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	job := CronJob{ID: "job-legacy-cwd", OwnerUserID: "123", TargetChatID: 123, ScheduleType: "cron",
		CronExpr: "0 9 * * *", Prompt: "Set cwd to " + cwd + " and report", Active: true}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	stored, err := store.GetJob(ctx, job.ID)
	if err != nil || stored == nil {
		t.Fatalf("GetJob() = %v, %v", stored, err)
	}
	definition, err := approvalFingerprint(*stored)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.saveApproval(ctx, job.ID, "123", definition, strings.Repeat("d", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`DROP TABLE cron_approval_notices`); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewSQLiteCronStore(path)
	if err != nil {
		t.Fatalf("reopen with a legacy empty-cwd job: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	var approvals int
	if err := reopened.db.QueryRow(`SELECT COUNT(*) FROM cron_job_approvals WHERE job_id = ?`, job.ID).Scan(&approvals); err != nil {
		t.Fatal(err)
	}
	if approvals != 0 {
		t.Fatal("backfill did not run: the legacy job kept its approval, so the test proves nothing")
	}
}

// F3: a leftover row must not notify while the job holds an approval (downgrade case).
func TestApprovalNoticeLeftoverRowWithApprovalIsNotSent(t *testing.T) {
	ctx := context.Background()
	f := newApprovedCwdFixture(t, dueRecurringJob("job-f3-leftover", t.TempDir()), nil)
	if _, err := f.store.db.ExecContext(ctx, insertApprovalNoticeSQL, f.job.ID); err != nil {
		t.Fatal(err)
	}
	sender := &recordingNoticeSender{}
	if err := noticeDispatcher(f, sender, &stepClock{now: noticeNow}).PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sender.notices) != 0 {
		t.Fatalf("leftover row notified a job that holds an approval: %d", len(sender.notices))
	}
}

// F3: a notice queued before a re-approval must not be sent after it.
func TestApprovalNoticeReapprovalBeforeSendCancelsNotice(t *testing.T) {
	ctx := context.Background()
	f := newApprovedCwdFixture(t, dueRecurringJob("job-f3-reapprove", t.TempDir()), nil)
	changePrompt(t, f, "changed prompt")
	f.job = f.reload(t, f.job.ID)
	f.approve(t)
	sender := &recordingNoticeSender{}
	if err := noticeDispatcher(f, sender, &stepClock{now: noticeNow}).PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sender.notices) != 0 {
		t.Fatalf("notice sent after re-approval: %d", len(sender.notices))
	}
}

// F3b: an old sent row must not silence a later invalidation.
func TestApprovalNoticeLaterInvalidationIsNotSilencedByOldSentRow(t *testing.T) {
	ctx := context.Background()
	f := newApprovedCwdFixture(t, dueRecurringJob("job-f3b-sent", t.TempDir()), nil)
	if _, err := f.store.db.ExecContext(ctx, insertApprovalNoticeSQL, f.job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.db.ExecContext(ctx, `UPDATE cron_approval_notices SET sent_at = ? WHERE job_id = ?`, noticeNow, f.job.ID); err != nil {
		t.Fatal(err)
	}
	changePrompt(t, f, "changed prompt")
	sender := &recordingNoticeSender{}
	if err := noticeDispatcher(f, sender, &stepClock{now: noticeNow}).PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sender.notices) != 1 {
		t.Fatalf("later invalidation notices = %d, want 1", len(sender.notices))
	}
}

// F4: deleting the job removes its notice, as it removes its approval.
func TestApprovalNoticeRemovedWithItsJob(t *testing.T) {
	ctx := context.Background()
	f := newApprovedCwdFixture(t, dueRecurringJob("job-f4-delete", t.TempDir()), nil)
	if _, err := f.store.db.ExecContext(ctx, insertApprovalNoticeSQL, f.job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.db.ExecContext(ctx, `DELETE FROM cron_jobs WHERE id = ?`, f.job.ID); err != nil {
		t.Fatal(err)
	}
	if n := noticeRows(t, f); n != 0 {
		t.Fatalf("notice rows after job delete = %d, want 0", n)
	}
}

type cancellingNoticeSender struct {
	cancel context.CancelFunc
	sent   int
}

func (s *cancellingNoticeSender) SendApprovalNotice(_ context.Context, _ ApprovalNotice) error {
	s.sent++
	s.cancel()
	return nil
}

// F6: a successful send is recorded even when the poll is cancelled during the send.
func TestApprovalNoticeSentStateSurvivesCancelledPoll(t *testing.T) {
	f := newApprovedCwdFixture(t, dueRecurringJob("job-f6-cancel", t.TempDir()), nil)
	changePrompt(t, f, "changed prompt")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sender := &cancellingNoticeSender{cancel: cancel}
	d := noticeDispatcher(f, sender, &stepClock{now: noticeNow})
	if err := d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.PollOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sender.sent != 1 {
		t.Fatalf("notice re-sent after a successful send: %d", sender.sent)
	}
}

// F9: a database error in the verify hook defers the occurrence; a once job stays active.
func TestApprovalNoticeVerifyDatabaseErrorDefersOnceJob(t *testing.T) {
	far := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	due := noticeNow.Add(-time.Minute)
	job := CronJob{ID: "job-f9-once", Cwd: t.TempDir(), ScheduleType: "once", RunAt: &far, Prompt: "report", NextRunAt: &due}
	f := newApprovedCwdFixture(t, job, nil)
	if _, err := f.store.db.Exec(`UPDATE cron_job_approvals SET policy_hash = ? WHERE job_id = ?`, strings.Repeat("a", 64), f.job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.db.Exec(`CREATE TRIGGER fail_approval_discard BEFORE DELETE ON cron_job_approvals BEGIN SELECT RAISE(ABORT, 'simulated database failure'); END`); err != nil {
		t.Fatal(err)
	}
	runDueOnce(t, f, noticeNow)
	if n := len(f.executionRows(t)); n != 0 {
		t.Fatalf("occurrence ran %d times after a database error", n)
	}
	stored := f.reload(t, f.job.ID)
	if !stored.Active || stored.NextRunAt == nil || !stored.NextRunAt.Equal(due) {
		t.Fatalf("database error consumed the once job: active=%v next=%v", stored.Active, stored.NextRunAt)
	}
}
