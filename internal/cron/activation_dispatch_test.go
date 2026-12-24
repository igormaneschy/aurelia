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

// fakeCardSender records cards and returns scripted errors in order.
type fakeCardSender struct {
	msgs  []CardMessage
	errs  []error
	panic bool
	block bool
}

func (f *fakeCardSender) SendCard(ctx context.Context, msg CardMessage) error {
	f.msgs = append(f.msgs, msg)
	if f.panic {
		panic("sender exploded")
	}
	if f.block {
		<-ctx.Done()
		return ctx.Err()
	}
	if len(f.errs) > 0 {
		err := f.errs[0]
		f.errs = f.errs[1:]
		return err
	}
	return nil
}

type fakeCardReviews struct{ err error }

func (f fakeCardReviews) ReviewDigest(_ context.Context, jobID, _ string) (*ApprovalReview, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &ApprovalReview{Digest: "0123456789abcdef", Job: CronJob{ID: jobID}}, nil
}

type fakeCardPolicy struct {
	owners map[int64]bool
	groups map[int64]bool
}

func (p fakeCardPolicy) OwnerAllowed(id int64) bool { return p.owners[id] }
func (p fakeCardPolicy) GroupAllowed(id int64) bool { return p.groups[id] }

type stepClock struct{ now time.Time }

func (c *stepClock) Now() time.Time { return c.now }

// markFailStore loses the sent mark, as a crash between send and mark would.
type markFailStore struct{ *SQLiteCronStore }

func (markFailStore) MarkActivationCardSent(context.Context, string, time.Time) error {
	return errors.New("crash before mark")
}

// raceStore runs hook between listing the due cards and the recheck.
type raceStore struct {
	*SQLiteCronStore
	hook func()
}

func (s raceStore) ListDueActivationCards(ctx context.Context, now time.Time, limit int) ([]ActivationCard, error) {
	cards, err := s.SQLiteCronStore.ListDueActivationCards(ctx, now, limit)
	s.hook()
	return cards, err
}

type cardHarness struct {
	store  *SQLiteCronStore
	sender *fakeCardSender
	clock  *stepClock
	d      *ActivationCardDispatcher
}

func newCardHarness(t *testing.T, store *SQLiteCronStore, reviews CardReviews) *cardHarness {
	t.Helper()
	h := &cardHarness{store: store, sender: &fakeCardSender{}, clock: &stepClock{now: time.Now().UTC()}}
	policy := fakeCardPolicy{owners: map[int64]bool{100: true}, groups: map[int64]bool{-1001: true}}
	h.d = NewActivationCardDispatcher(CardPorts{Store: store, Reviews: reviews, Sender: h.sender, Policy: policy, Clock: h.clock})
	return h
}

func newCardStore(t *testing.T) *SQLiteCronStore {
	t.Helper()
	store, err := NewSQLiteCronStore(filepath.Join(t.TempDir(), "cron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func cardTestJob(id, owner string, chatID int64, threadID int) CronJob {
	next := time.Now().Add(time.Hour).UTC()
	return CronJob{ID: id, OwnerUserID: owner, TargetChatID: chatID, TargetThreadID: threadID,
		ScheduleType: "cron", CronExpr: "0 9 * * *", Prompt: "relatorio diario", NextRunAt: &next, CreatedAt: time.Now().UTC()}
}

func cardAttempts(t *testing.T, store *SQLiteCronStore, jobID string) int {
	t.Helper()
	var n int
	if err := store.db.QueryRow(`SELECT attempts FROM cron_activation_cards WHERE job_id = ?`, jobID).Scan(&n); err != nil {
		t.Fatalf("read attempts: %v", err)
	}
	return n
}

func jobTarget(t *testing.T, store *SQLiteCronStore, jobID string) (int64, int) {
	t.Helper()
	job, err := store.GetJob(context.Background(), jobID)
	if err != nil || job == nil {
		t.Fatalf("get job %s: %v", jobID, err)
	}
	return job.TargetChatID, job.TargetThreadID
}

func TestActivationCardDispatch_LegacyJobGetsNoCard(t *testing.T) {
	t.Parallel()
	store := newCardStore(t)
	// Legacy, Telegram-created and startup jobs use CreateJob: no outbox row.
	if err := store.CreateJob(context.Background(), cardTestJob("card-legacy", "100", -1001, 9)); err != nil {
		t.Fatal(err)
	}
	h := newCardHarness(t, store, fakeCardReviews{})
	if err := h.d.PollOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(h.sender.msgs) != 0 {
		t.Fatalf("a job without an outbox row must get no card, got %d", len(h.sender.msgs))
	}
}

func TestActivationCardDispatch_CLIGroupCardLandsInItsThread(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := newCardStore(t)
	if err := store.CreateJobWithActivationCard(ctx, cardTestJob("card-cli", "100", -1001, 9)); err != nil {
		t.Fatal(err)
	}
	h := newCardHarness(t, store, fakeCardReviews{})
	if err := h.d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(h.sender.msgs) != 1 {
		t.Fatalf("want one card, got %d", len(h.sender.msgs))
	}
	msg := h.sender.msgs[0]
	if msg.ChatID != -1001 || msg.ThreadID != 9 || msg.Fallback {
		t.Fatalf("card must land in the job's own group thread, got %+v", msg)
	}
	if chat, thread := jobTarget(t, store, "card-cli"); chat != -1001 || thread != 9 {
		t.Fatalf("an allowed destination must not move the target, got %d/%d", chat, thread)
	}
	if err := h.d.PollOnce(ctx); err != nil || len(h.sender.msgs) != 1 {
		t.Fatalf("a sent card must not be sent again: sends=%d err=%v", len(h.sender.msgs), err)
	}
}

func TestActivationCardDispatch_UnauthorizedDestinationFallsBackToPrivate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, chat := range map[string]int64{"unauthorized group": -2002, "foreign private chat": 200} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := newCardStore(t)
			if err := store.CreateJobWithActivationCard(ctx, cardTestJob("card-fb", "100", chat, 4)); err != nil {
				t.Fatal(err)
			}
			h := newCardHarness(t, store, fakeCardReviews{})
			if err := h.d.PollOnce(ctx); err != nil {
				t.Fatal(err)
			}
			if len(h.sender.msgs) != 1 || h.sender.msgs[0].ChatID != 100 || h.sender.msgs[0].ThreadID != 0 || !h.sender.msgs[0].Fallback {
				t.Fatalf("card must fall back to the owner's private chat, got %+v", h.sender.msgs)
			}
			if c, th := jobTarget(t, store, "card-fb"); c != 100 || th != 0 {
				t.Fatalf("delivery must move to the private chat before presenting, got %d/%d", c, th)
			}
		})
	}
}

func TestActivationCardDispatch_DisallowedOwnerSendsNothingAndRetries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := newCardStore(t)
	if err := store.CreateJobWithActivationCard(ctx, cardTestJob("card-owner", "300", -1001, 9)); err != nil {
		t.Fatal(err)
	}
	h := newCardHarness(t, store, fakeCardReviews{})
	if err := h.d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(h.sender.msgs) != 0 {
		t.Fatal("a disallowed owner must get no card")
	}
	if n := cardAttempts(t, store, "card-owner"); n != 1 {
		t.Fatalf("the failure must count as one attempt, got %d", n)
	}
}

func TestActivationCardDispatch_InternalJobCardGoesPrivateWithoutMovingTarget(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := newCardStore(t)
	if err := store.CreateJobWithActivationCard(ctx, cardTestJob("card-internal", "100", 0, 0)); err != nil {
		t.Fatal(err)
	}
	h := newCardHarness(t, store, fakeCardReviews{})
	if err := h.d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(h.sender.msgs) != 1 || h.sender.msgs[0].ChatID != 100 || h.sender.msgs[0].ThreadID != 0 || h.sender.msgs[0].Fallback {
		t.Fatalf("internal job must get its card privately, not as a fallback: %+v", h.sender.msgs)
	}
	if c, _ := jobTarget(t, store, "card-internal"); c != 0 {
		t.Fatalf("an internal job keeps its target, got chat %d", c)
	}
}

func TestActivationCardDispatch_PermanentErrorFallsBackOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	gone := fmt.Errorf("send: %w", ErrCardDestinationGone)
	store := newCardStore(t)
	if err := store.CreateJobWithActivationCard(ctx, cardTestJob("card-gone", "100", -1001, 9)); err != nil {
		t.Fatal(err)
	}
	h := newCardHarness(t, store, fakeCardReviews{})
	h.sender.errs = []error{gone}
	if err := h.d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(h.sender.msgs) != 2 || h.sender.msgs[1].ChatID != 100 || h.sender.msgs[1].ThreadID != 0 {
		t.Fatalf("a gone destination must fall back once to the private chat, got %+v", h.sender.msgs)
	}
}

func TestActivationCardDispatch_PrivateFallbackGoneIsNotRetriedAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	gone := fmt.Errorf("send: %w", ErrCardDestinationGone)
	store := newCardStore(t)
	if err := store.CreateJobWithActivationCard(ctx, cardTestJob("card-gone2", "100", -1001, 9)); err != nil {
		t.Fatal(err)
	}
	h := newCardHarness(t, store, fakeCardReviews{})
	h.sender.errs = []error{gone, gone, nil}
	if err := h.d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(h.sender.msgs) != 2 {
		t.Fatalf("fallback must happen once; the second gone error is a recorded attempt, got %d sends", len(h.sender.msgs))
	}
	if n := cardAttempts(t, store, "card-gone2"); n != 1 {
		t.Fatalf("the exhausted fallback must count one attempt, got %d", n)
	}
}

func TestActivationCardDispatch_TransientRetriesAreBounded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := newCardStore(t)
	if err := store.CreateJobWithActivationCard(ctx, cardTestJob("card-retry", "100", -1001, 9)); err != nil {
		t.Fatal(err)
	}
	h := newCardHarness(t, store, fakeCardReviews{})
	h.sender.errs = []error{errors.New("timeout"), errors.New("timeout"), errors.New("timeout"), nil}
	for i := 0; i < 4; i++ {
		h.clock.now = h.clock.now.Add(24 * time.Hour) // every backoff has elapsed
		if err := h.d.PollOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(h.sender.msgs) != MaxActivationCardAttempts {
		t.Fatalf("transient failures must stop after %d attempts, got %d sends", MaxActivationCardAttempts, len(h.sender.msgs))
	}
	if n := cardAttempts(t, store, "card-retry"); n != MaxActivationCardAttempts {
		t.Fatalf("attempts recorded %d, want %d", n, MaxActivationCardAttempts)
	}
}

func TestActivationCardDispatch_CrashBetweenSendAndMarkIsHarmlessDuplicate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := newCardStore(t)
	if err := store.CreateJobWithActivationCard(ctx, cardTestJob("card-dup", "100", -1001, 9)); err != nil {
		t.Fatal(err)
	}
	h := newCardHarness(t, store, fakeCardReviews{})
	h.d.ports.Store = markFailStore{store}
	if err := h.d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	h.d.ports.Store = store
	h.clock.now = h.clock.now.Add(time.Minute)
	if err := h.d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(h.sender.msgs) != 2 {
		t.Fatalf("an unmarked card is due again: want a duplicate send, got %d", len(h.sender.msgs))
	}
	if jobs, err := store.ListJobsByOwner(ctx, "100"); err != nil || len(jobs) != 1 || jobs[0].ApprovalRecorded {
		t.Fatalf("a duplicate card must not change approval state: %+v %v", jobs, err)
	}
}

func TestActivationCardDispatch_DeletedOrApprovedBetweenListAndSendSendsNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, race := range map[string]func(*SQLiteCronStore){
		"deleted": func(s *SQLiteCronStore) { _ = s.DeleteJob(ctx, "card-race") },
		"approved": func(s *SQLiteCronStore) {
			job := cardTestJob("card-race", "100", -1001, 9)
			hash, _ := approvalFingerprint(job)
			_ = s.saveApproval(ctx, job.ID, job.OwnerUserID, hash, strings.Repeat("a", 64))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := newCardStore(t)
			if err := store.CreateJobWithActivationCard(ctx, cardTestJob("card-race", "100", -1001, 9)); err != nil {
				t.Fatal(err)
			}
			h := newCardHarness(t, store, fakeCardReviews{})
			h.d.ports.Store = raceStore{SQLiteCronStore: store, hook: func() { race(store) }}
			if err := h.d.PollOnce(ctx); err != nil {
				t.Fatal(err)
			}
			if len(h.sender.msgs) != 0 {
				t.Fatalf("a job %s after listing must get no card", name)
			}
		})
	}
}

func TestActivationCardDispatch_PollIsCappedPerCycle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := newCardStore(t)
	for i := 0; i < cardPollLimit+2; i++ {
		id := "card-cap-" + string(rune('a'+i))
		if err := store.CreateJobWithActivationCard(ctx, cardTestJob(id, "100", -1001, 9)); err != nil {
			t.Fatal(err)
		}
	}
	h := newCardHarness(t, store, fakeCardReviews{})
	if err := h.d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(h.sender.msgs) != cardPollLimit {
		t.Fatalf("one poll must send at most %d cards, got %d", cardPollLimit, len(h.sender.msgs))
	}
}

func TestActivationCardDispatch_ReviewFailureCountsAttempt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := newCardStore(t)
	if err := store.CreateJobWithActivationCard(ctx, cardTestJob("card-digest", "100", -1001, 9)); err != nil {
		t.Fatal(err)
	}
	h := newCardHarness(t, store, fakeCardReviews{err: errors.New("prepare failed")})
	if err := h.d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(h.sender.msgs) != 0 || cardAttempts(t, store, "card-digest") != 1 {
		t.Fatalf("a digest failure must send nothing and count one attempt, sends=%d", len(h.sender.msgs))
	}
}

func TestActivationCardDispatch_ExpiredOneShotIsFlagged(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := newCardStore(t)
	job := cardTestJob("card-once", "100", -1001, 9)
	past := time.Now().Add(-time.Hour).UTC()
	job.ScheduleType, job.RunAt, job.NextRunAt = "once", &past, &past
	if err := store.CreateJobWithActivationCard(ctx, job); err != nil {
		t.Fatal(err)
	}
	h := newCardHarness(t, store, fakeCardReviews{})
	if err := h.d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(h.sender.msgs) != 1 || !h.sender.msgs[0].Expired {
		t.Fatalf("an expired one-shot card must be flagged so it offers no Ativar: %+v", h.sender.msgs)
	}
}

func TestActivationCardDispatch_PanicAndTimeoutAreContained(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := newCardStore(t)
	if err := store.CreateJobWithActivationCard(ctx, cardTestJob("card-panic", "100", -1001, 9)); err != nil {
		t.Fatal(err)
	}
	h := newCardHarness(t, store, fakeCardReviews{})
	h.sender.panic = true
	if err := h.d.PollOnce(ctx); err == nil {
		t.Fatal("a panicking sender must surface as a poll error, not crash")
	}
	h.sender.panic, h.sender.block = false, true
	h.d.sendTimeout = 10 * time.Millisecond
	if err := h.d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if n := cardAttempts(t, store, "card-panic"); n != 1 {
		t.Fatalf("a send that times out must count one attempt, got %d", n)
	}
}

func TestActivationCardDispatch_RunStopsOnCancel(t *testing.T) {
	t.Parallel()
	store := newCardStore(t)
	h := newCardHarness(t, store, fakeCardReviews{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		h.d.Run(ctx, time.Millisecond)
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("dispatcher must stop promptly after cancellation")
	}
}
