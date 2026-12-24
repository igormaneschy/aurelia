package cron

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

// retiredStore reports the named jobs as already approved while their outbox
// rows stay due: the state between an approval and the row's retirement.
type retiredStore struct {
	*SQLiteCronStore
	approved map[string]bool
}

func (s retiredStore) GetJob(ctx context.Context, jobID string) (*CronJob, error) {
	job, err := s.SQLiteCronStore.GetJob(ctx, jobID)
	if err == nil && job != nil && s.approved[jobID] {
		job.ApprovalRecorded = true
	}
	return job, err
}

func TestActivationCardDispatch_RetiredRowsDoNotOccupyTheCap(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := newCardStore(t)
	approved := map[string]bool{}
	for i := 0; i < cardPollLimit; i++ {
		id := "a-approved-" + string(rune('0'+i))
		approved[id] = true
		if err := store.CreateJobWithActivationCard(ctx, cardTestJob(id, "100", -1001, 9)); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.CreateJobWithActivationCard(ctx, cardTestJob("z-pending", "100", -1001, 9)); err != nil {
		t.Fatal(err)
	}
	h := newCardHarness(t, store, fakeCardReviews{})
	h.d.ports.Store = retiredStore{SQLiteCronStore: store, approved: approved}
	if err := h.d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(h.sender.msgs) != 0 {
		t.Fatalf("approved rows must not produce cards, got %d", len(h.sender.msgs))
	}
	if err := h.d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(h.sender.msgs) != 1 || h.sender.msgs[0].Job.ID != "z-pending" {
		t.Fatalf("the pending card must go out once retired rows free the cap, got %d sends", len(h.sender.msgs))
	}
}

func TestActivationCardDispatch_OwnPrivateChatWithThreadMovesToThreadZero(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := newCardStore(t)
	if err := store.CreateJobWithActivationCard(ctx, cardTestJob("card-own-thread", "100", 100, 7)); err != nil {
		t.Fatal(err)
	}
	h := newCardHarness(t, store, fakeCardReviews{})
	if err := h.d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(h.sender.msgs) != 1 || h.sender.msgs[0].ChatID != 100 || h.sender.msgs[0].ThreadID != 0 {
		t.Fatalf("the owner's private chat must be presented at thread 0, got %+v", h.sender.msgs)
	}
	if c, th := jobTarget(t, store, "card-own-thread"); c != 100 || th != 0 {
		t.Fatalf("the stored target must move to thread 0 before presenting, got %d/%d", c, th)
	}
}

// lockedLog collects slog output written from dispatcher goroutines.
type lockedLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// Not parallel: it replaces the process-wide logger for its duration.
func TestActivationCardDispatch_DisallowedOwnerLogsNoDestination(t *testing.T) {
	logs := &lockedLog{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	ctx := context.Background()
	store := newCardStore(t)
	if err := store.CreateJobWithActivationCard(ctx, cardTestJob("card-no-dest", "300", -1001, 9)); err != nil {
		t.Fatal(err)
	}
	h := newCardHarness(t, store, fakeCardReviews{})
	if err := h.d.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if out := logs.String(); !strings.Contains(out, "owner is not an allowed user") || !strings.Contains(out, "card-no-dest") {
		t.Fatalf("a job with no allowed destination must log the failure, got %q", out)
	}
}
