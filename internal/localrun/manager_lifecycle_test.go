package localrun

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestManagerStartSameSessionRightAfterTerminal(t *testing.T) {
	const chatID = int64(61)
	m := NewManager(Options{})
	defer m.Close(context.Background())

	run, control := startControlled(t, m, chatID)
	close(control.release)
	waitRun(t, run)

	next, nextControl := startControlled(t, m, chatID)
	defer func() {
		close(nextControl.release)
		waitRun(t, next)
	}()

	infos := m.List(context.Background(), chatID, 0, 10)
	count := 0
	for _, info := range infos {
		if info.RunID != run.ID {
			continue
		}
		count++
		if info.State != string(StateCompleted) {
			t.Fatalf("terminal run state = %q, want completed", info.State)
		}
		if info.CompletedAt == nil || info.CompletedAt.IsZero() {
			t.Fatal("terminal run missing CompletedAt")
		}
	}
	if count != 1 {
		t.Fatalf("terminal run listed %d times, want 1", count)
	}
}

func TestManagerCloseAwaitsControlledWorkers(t *testing.T) {
	m := NewManager(Options{})
	started := make(chan struct{})
	cancelSeen := make(chan struct{})
	release := make(chan struct{})
	if _, err := m.Start(StartOptions{
		ChatID: 71,
		Execute: func(ctx context.Context, _ *Output) (func(), error) {
			close(started)
			<-ctx.Done()
			close(cancelSeen)
			<-release
			return nil, ctx.Err()
		},
	}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	<-started

	closed := make(chan struct{})
	go func() {
		m.Close(context.Background())
		close(closed)
	}()

	select {
	case <-cancelSeen:
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not cancel active worker")
	}
	select {
	case <-closed:
		t.Fatal("Close returned before worker finished")
	default:
	}
	close(release)
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not return after worker finished")
	}
}

type closeRaceProbe struct {
	closeReturned atomic.Bool
	ranAfterClose atomic.Bool
	executed      atomic.Int32
	finished      atomic.Int32
	accepted      atomic.Int32
	mu            sync.Mutex
	runs          []*Run
	starters      sync.WaitGroup
}

func (p *closeRaceProbe) execute(ctx context.Context, _ *Output) (func(), error) {
	if p.closeReturned.Load() {
		p.ranAfterClose.Store(true)
	}
	p.executed.Add(1)
	defer p.finished.Add(1)
	<-ctx.Done()
	return nil, ctx.Err()
}

func (p *closeRaceProbe) submit(m *Manager, chatID int64, start <-chan struct{}, t *testing.T) {
	p.starters.Add(1)
	go func() {
		defer p.starters.Done()
		<-start
		run, err := m.Start(StartOptions{ChatID: chatID, Execute: p.execute})
		if err != nil {
			if !errors.Is(err, ErrClosed) {
				t.Errorf("Start err = %v, want nil or ErrClosed", err)
			}
			return
		}
		p.accepted.Add(1)
		p.mu.Lock()
		p.runs = append(p.runs, run)
		p.mu.Unlock()
	}()
}

func assertCloseRaceOutcome(t *testing.T, iteration int, probe *closeRaceProbe, finishedAtClose int32) {
	t.Helper()
	if probe.ranAfterClose.Load() {
		t.Fatalf("iteration %d: worker executed after Close returned", iteration)
	}
	if got, want := probe.executed.Load(), probe.accepted.Load(); got != want {
		t.Fatalf("iteration %d: executed = %d, accepted = %d", iteration, got, want)
	}
	if got, want := finishedAtClose, probe.accepted.Load(); got != want {
		t.Fatalf("iteration %d: finished at Close return = %d, accepted = %d", iteration, got, want)
	}
}

func TestManagerConcurrentStartCloseNoWorkerAfterClose(t *testing.T) {
	const iterations = 100
	const starters = 8
	totalAccepted := 0
	for i := 0; i < iterations; i++ {
		m := NewManager(Options{})
		probe := &closeRaceProbe{}
		start := make(chan struct{})
		closeDone := make(chan struct{})
		go func() {
			<-start
			m.Close(context.Background())
			probe.closeReturned.Store(true)
			close(closeDone)
		}()
		for j := 0; j < starters; j++ {
			probe.submit(m, int64(j+1), start, t)
		}
		close(start)
		<-closeDone
		finishedAtClose := probe.finished.Load()
		probe.starters.Wait()
		for _, run := range probe.runs {
			select {
			case <-run.Done():
			case <-time.After(2 * time.Second):
				t.Fatal("accepted run did not finish")
			}
		}
		totalAccepted += int(probe.accepted.Load())
		assertCloseRaceOutcome(t, i, probe, finishedAtClose)
		if _, err := m.Start(StartOptions{ChatID: 99, Execute: func(context.Context, *Output) (func(), error) { return nil, nil }}); !errors.Is(err, ErrClosed) {
			t.Fatalf("iteration %d: Start after Close err = %v, want ErrClosed", i, err)
		}
	}
	if totalAccepted == 0 {
		t.Fatal("concurrent stress never accepted a Start before Close")
	}
}
