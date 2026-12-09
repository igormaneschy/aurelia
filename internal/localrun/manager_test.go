package localrun

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/ipc"
	"github.com/igormaneschy/aurelia/internal/runlog"
)

type runControl struct {
	started chan struct{}
	release chan struct{}
}

func startControlled(t *testing.T, m *Manager, chatID int64) (*Run, *runControl) {
	t.Helper()
	control := &runControl{started: make(chan struct{}), release: make(chan struct{})}
	run, err := m.Start(StartOptions{
		ChatID: chatID,
		Execute: func(ctx context.Context, out *Output) (func(), error) {
			close(control.started)
			select {
			case <-control.release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			_, _ = out.SendReply(chatID, 0, "done")
			return func() {}, nil
		},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	select {
	case <-control.started:
	case <-time.After(2 * time.Second):
		t.Fatal("run did not start")
	}
	return run, control
}

func waitRun(t *testing.T, run *Run) {
	t.Helper()
	select {
	case <-run.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("run did not finish")
	}
}

func TestManagerPerSession(t *testing.T) {
	m := NewManager(Options{})
	defer m.Close(context.Background())

	run1, control1 := startControlled(t, m, 1)
	run2, control2 := startControlled(t, m, 2)

	if run1.isTerminal() || run2.isTerminal() {
		t.Fatal("runs should still be active")
	}
	if _, err := m.Start(StartOptions{ChatID: 1, Execute: func(context.Context, *Output) (func(), error) { return nil, nil }}); !errors.Is(err, ErrBusy) {
		t.Fatalf("second run on same session err = %v, want ErrBusy", err)
	}

	close(control1.release)
	waitRun(t, run1)
	if run2.isTerminal() {
		t.Fatal("finishing one session must not finish another")
	}

	close(control2.release)
	waitRun(t, run2)
}

func TestManagerCancelScoped(t *testing.T) {
	m := NewManager(Options{})
	defer m.Close(context.Background())

	run1, control1 := startControlled(t, m, 11)
	run2, control2 := startControlled(t, m, 12)

	if !m.Cancel(11, "") {
		t.Fatal("Cancel returned false for an active run")
	}
	waitRun(t, run1)
	if got := run1.info().State; got != string(StateCancelled) {
		t.Fatalf("run1 state = %q, want cancelled", got)
	}
	if run2.isTerminal() {
		t.Fatal("cancelling one session must not cancel another")
	}
	if m.Cancel(11, "") {
		t.Fatal("Cancel returned true for an idle session")
	}

	close(control1.release)
	close(control2.release)
	waitRun(t, run2)
}

func TestManagerAttachAfterSeq(t *testing.T) {
	m := NewManager(Options{})
	defer m.Close(context.Background())

	run, err := m.Start(StartOptions{
		ChatID: 21,
		Execute: func(_ context.Context, out *Output) (func(), error) {
			_, _ = out.SendText(21, 0, "a")
			_, _ = out.SendText(21, 0, "b")
			_, _ = out.SendReply(21, 0, "done")
			return nil, nil
		},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitRun(t, run)

	var events []ipc.IPCEvent
	err = m.Attach(context.Background(), 21, run.ID, 1, func(event ipc.IPCEvent) error {
		events = append(events, event)
		return nil
	})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if len(events) == 0 {
		t.Fatal("Attach returned no events")
	}
	if events[0].Body != "b" {
		t.Fatalf("first event body = %q, want b (seq 1 must be skipped)", events[0].Body)
	}
	last := events[len(events)-1]
	if last.Type != ipc.EventTypeStreamEnd {
		t.Fatalf("last event type = %q, want stream_end", last.Type)
	}
	for _, event := range events {
		if event.Body == "a" {
			t.Fatal("Attach duplicated an event before after_seq")
		}
	}
}

func TestManagerAttachCompleted(t *testing.T) {
	m := NewManager(Options{})
	defer m.Close(context.Background())

	run, err := m.Start(StartOptions{
		ChatID: 22,
		Execute: func(_ context.Context, out *Output) (func(), error) {
			_, _ = out.SendReply(22, 0, "finished")
			return nil, nil
		},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitRun(t, run)

	var events []ipc.IPCEvent
	if err := m.Attach(context.Background(), 22, run.ID, 0, func(event ipc.IPCEvent) error {
		events = append(events, event)
		return nil
	}); err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if len(events) < 3 {
		t.Fatalf("got %d events, want message + run_state + stream_end", len(events))
	}
	if events[0].Type != ipc.EventTypeMessage || events[0].Body != "finished" {
		t.Fatalf("first event = %#v, want message finished", events[0])
	}
}

func TestRunBufferBounded(t *testing.T) {
	run := newRun("", 1, 0, 0, "", 2, time.Now)
	run.append(ipc.IPCEvent{Type: ipc.EventTypeMessage, Body: "one"})
	run.append(ipc.IPCEvent{Type: ipc.EventTypeMessage, Body: "two"})
	run.append(ipc.IPCEvent{Type: ipc.EventTypeMessage, Body: "three"})

	events, firstSeq, _, _ := run.snapshot(0)
	if firstSeq != 2 {
		t.Fatalf("first seq = %d, want 2", firstSeq)
	}
	if len(events) != 2 || events[0].Body != "two" || events[1].Body != "three" {
		t.Fatalf("buffered events = %#v, want two/three", events)
	}
}

func TestRunGapOnOverflow(t *testing.T) {
	m := NewManager(Options{BufferLimit: 2})
	defer m.Close(context.Background())

	run, err := m.Start(StartOptions{
		ChatID: 41,
		Execute: func(_ context.Context, out *Output) (func(), error) {
			for _, text := range []string{"one", "two", "three"} {
				_, _ = out.SendText(41, 0, text)
			}
			_, _ = out.SendReply(41, 0, "done")
			return nil, nil
		},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitRun(t, run)

	var events []ipc.IPCEvent
	if err := m.Attach(context.Background(), 41, run.ID, 0, func(event ipc.IPCEvent) error {
		events = append(events, event)
		return nil
	}); err != nil {
		t.Fatalf("Attach: %v", err)
	}
	var gap *ipc.RunGapPayload
	for _, event := range events {
		if event.Type == ipc.EventTypeRunGap {
			var payload ipc.RunGapPayload
			if err := json.Unmarshal([]byte(event.Body), &payload); err != nil {
				t.Fatalf("decode gap: %v", err)
			}
			gap = &payload
			break
		}
	}
	if gap == nil || gap.Dropped == 0 {
		t.Fatalf("gap payload = %#v, want dropped > 0", gap)
	}
}

func TestManagerRetention(t *testing.T) {
	base := time.Now()
	m := NewManager(Options{RecentRetention: time.Minute})
	m.now = func() time.Time { return base }
	defer m.Close(context.Background())

	run, err := m.Start(StartOptions{
		ChatID: 42,
		Execute: func(_ context.Context, out *Output) (func(), error) {
			_, _ = out.SendReply(42, 0, "done")
			return nil, nil
		},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitRun(t, run)
	if infos := m.List(context.Background(), 42, 0, 10); len(infos) != 1 {
		t.Fatalf("before retention: got %d runs, want 1", len(infos))
	}
	m.now = func() time.Time { return base.Add(2 * time.Minute) }
	if infos := m.List(context.Background(), 42, 0, 10); len(infos) != 0 {
		t.Fatalf("after retention: got %d runs, want 0", len(infos))
	}
}

func TestManagerEmitsGeneratedFiles(t *testing.T) {
	project := t.TempDir()
	store, err := runlog.NewSQLiteStore(filepath.Join(t.TempDir(), "runlog.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	started := time.Now().Add(-time.Second)
	if err := store.Start(ctx, runlog.RunRecord{
		RunID: "run-file", ChatID: 51, RequestID: "req-file", CWD: project,
		Status: runlog.RunRunning, StartedAt: started,
	}); err != nil {
		t.Fatalf("Start: %v", err)
	}

	m := NewManager(Options{RunLog: store})
	defer m.Close(context.Background())
	run, err := m.Start(StartOptions{
		ChatID:    51,
		RunID:     "run-file",
		EmitFiles: true,
		Execute: func(_ context.Context, out *Output) (func(), error) {
			if err := os.WriteFile(filepath.Join(project, "gerado.txt"), []byte("hello"), 0o600); err != nil {
				t.Errorf("WriteFile: %v", err)
			}
			_, _ = out.SendReply(51, 0, "done")
			return nil, nil
		},
	})
	if err != nil {
		t.Fatalf("Start manager: %v", err)
	}
	waitRun(t, run)

	var generated []ipc.GeneratedFile
	if err := m.Attach(context.Background(), 51, run.ID, 0, func(event ipc.IPCEvent) error {
		if event.Type == ipc.EventTypeFile {
			var file ipc.GeneratedFile
			if err := json.Unmarshal([]byte(event.Body), &file); err != nil {
				return err
			}
			generated = append(generated, file)
		}
		return nil
	}); err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if len(generated) != 1 || generated[0].Name != "gerado.txt" || generated[0].RelPath != "gerado.txt" {
		t.Fatalf("generated = %#v", generated)
	}
}

func TestManagerSkipsGeneratedFilesWithoutIntent(t *testing.T) {
	project := t.TempDir()
	store, err := runlog.NewSQLiteStore(filepath.Join(t.TempDir(), "runlog.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	started := time.Now().Add(-time.Second)
	if err := store.Start(ctx, runlog.RunRecord{
		RunID: "run-no-files", ChatID: 52, RequestID: "req-no-files", CWD: project,
		Status: runlog.RunRunning, StartedAt: started,
	}); err != nil {
		t.Fatalf("Start: %v", err)
	}

	m := NewManager(Options{RunLog: store})
	defer m.Close(context.Background())
	run, err := m.Start(StartOptions{
		ChatID: 52,
		RunID:  "run-no-files",
		Execute: func(_ context.Context, out *Output) (func(), error) {
			if err := os.WriteFile(filepath.Join(project, "codigo.go"), []byte("package x"), 0o600); err != nil {
				t.Errorf("WriteFile: %v", err)
			}
			_, _ = out.SendReply(52, 0, "done")
			return nil, nil
		},
	})
	if err != nil {
		t.Fatalf("Start manager: %v", err)
	}
	waitRun(t, run)

	if err := m.Attach(context.Background(), 52, run.ID, 0, func(event ipc.IPCEvent) error {
		if event.Type == ipc.EventTypeFile {
			t.Fatalf("unexpected file event without intent: %s", event.Body)
		}
		return nil
	}); err != nil {
		t.Fatalf("Attach: %v", err)
	}
}

func TestRunOutputSequence(t *testing.T) {
	run := newRun("", 1, 0, 0, "", 16, time.Now)
	out := newOutput(run)
	_, _ = out.SendText(1, 0, "chunk")
	progress := out.NewProgress(1, 0)
	progress.ReportTool("bash", "echo")
	_, _ = out.SendReply(1, 0, "reply")

	events, _, _, _ := run.snapshot(0)
	if len(events) != 3 {
		t.Fatalf("got %d events, want 3", len(events))
	}
	for i, event := range events {
		if event.Seq != uint64(i+1) {
			t.Fatalf("event[%d].Seq = %d, want %d", i, event.Seq, i+1)
		}
	}
	if events[2].Type != ipc.EventTypeMessage {
		t.Fatalf("last event type = %q, want message", events[2].Type)
	}
}

func TestManagerListRecentFromRunlog(t *testing.T) {
	dir := t.TempDir()
	store, err := runlog.NewSQLiteStore(filepath.Join(dir, "runlog.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	if err := store.Start(ctx, runlog.RunRecord{
		RunID:     "run-1",
		ChatID:    31,
		Status:    runlog.RunRunning,
		StartedAt: time.Now().Add(-time.Minute),
	}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := store.Complete(ctx, "run-1", runlog.RunCompleted, "", "", ""); err != nil {
		t.Fatalf("Complete: %v", err)
	}

	m := NewManager(Options{RunLog: store})
	infos := m.List(ctx, 31, 0, 10)
	if len(infos) == 0 {
		t.Fatal("List returned no runs")
	}
	if infos[0].RunID != "run-1" || infos[0].State != string(StateCompleted) {
		t.Fatalf("run info = %#v, want run-1 completed", infos[0])
	}
}

func TestManagerClosedRejectsStart(t *testing.T) {
	m := NewManager(Options{})
	m.Close(context.Background())
	if _, err := m.Start(StartOptions{ChatID: 1, Execute: func(context.Context, *Output) (func(), error) { return nil, nil }}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Start after Close err = %v, want ErrClosed", err)
	}
}
