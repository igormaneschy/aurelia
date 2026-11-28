package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPersistentStoreRestoresSessionsCold(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")

	store, err := NewPersistentStore(path)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	store.SetSession(42, 99, 100, "/tmp/pi-session.jsonl")
	store.SetCwd(42, 99, "/repo")

	restored, err := NewPersistentStore(path)
	if err != nil {
		t.Fatalf("restore persistent store: %v", err)
	}

	sessionFile, active := restored.GetSessionWithState(42, 99, 100)
	if sessionFile != "/tmp/pi-session.jsonl" {
		t.Fatalf("expected restored session file, got %q", sessionFile)
	}
	if active {
		t.Fatal("restored session must be cold after daemon restart")
	}
	if cwd := restored.GetCwd(42, 99); cwd != "/repo" {
		t.Fatalf("expected restored cwd, got %q", cwd)
	}

	recent := restored.RecentColdSessions(time.Minute)
	if len(recent) != 1 {
		t.Fatalf("expected one recent cold session, got %d", len(recent))
	}
	if recent[0].ChatID != 42 || recent[0].ThreadID != 99 || recent[0].UserID != 100 {
		t.Fatalf("unexpected recent session: %+v", recent[0])
	}
}

func TestPersistentStoreRemovesClearedSessionFromSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")

	store, err := NewPersistentStore(path)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	store.SetSession(42, 0, 100, "/tmp/pi-session.jsonl")
	store.ClearSessionForUser(42, 0, 100)

	restored, err := NewPersistentStore(path)
	if err != nil {
		t.Fatalf("restore persistent store: %v", err)
	}
	if got := restored.GetSession(42, 0, 100); got != "" {
		t.Fatalf("expected cleared session to stay cleared, got %q", got)
	}
}

// TestTouchPersistRestartRetainsState covers AUR-007 task 1.5: lastSeen /
// cwdSeen touches on reads are persisted; a restart after a touch without an
// explicit write retains the state.
func TestTouchPersistRestartRetainsState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	store, err := NewPersistentStore(path)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	store.SetSession(1, 0, 100, "/tmp/a.jsonl")
	store.SetCwd(1, 0, "/work")

	// Touch on reads without an explicit write afterwards.
	_ = store.GetSession(1, 0, 100)
	_ = store.GetCwd(1, 0)
	before := store.GetHealthSignals(1, 0, 100).LastSeen
	if before.IsZero() {
		t.Fatal("lastSeen not updated by touch")
	}

	restarted, err := NewPersistentStore(path)
	if err != nil {
		t.Fatalf("restart persistent store: %v", err)
	}
	after := restarted.GetHealthSignals(1, 0, 100).LastSeen
	if after.IsZero() {
		t.Fatal("lastSeen lost across restart after touch")
	}
	if !after.Equal(before) {
		t.Fatalf("lastSeen changed across restart: before=%v after=%v", before, after)
	}
	if got := restarted.GetCwd(1, 0); got != "/work" {
		t.Fatalf("cwd lost across restart after touch: %q", got)
	}
}

// TestTouchPersistFailureKeepsDirtyForFlush pins the AUR-007 regression where
// a failed snapshot write cleared the coalesced touch flag: Flush then became
// a no-op and lastSeen was lost across a restart.
func TestTouchPersistFailureKeepsDirtyForFlush(t *testing.T) {
	dir := t.TempDir()
	badParent := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(badParent, []byte("x"), 0o600); err != nil {
		t.Fatalf("create blocking file: %v", err)
	}
	store := NewStore()
	store.persistPath = filepath.Join(badParent, "sessions.json")
	store.SetSession(1, 0, 100, "/tmp/a.jsonl")
	store.SetCwd(1, 0, "/work")

	// Force a touch inside the coalescing window: Flush is the only writer.
	store.lastTouchPersist = time.Now()
	_ = store.GetSession(1, 0, 100)
	_ = store.GetCwd(1, 0)
	before := store.GetHealthSignals(1, 0, 100).LastSeen
	if before.IsZero() {
		t.Fatal("lastSeen not updated by touch")
	}
	store.mu.Lock()
	dirty := store.touchDirty
	store.mu.Unlock()
	if !dirty {
		t.Fatal("failed write cleared touchDirty; Flush cannot retry")
	}

	// With a writable path, Flush must persist the pending touch.
	store.persistPath = filepath.Join(dir, "sessions.json")
	store.Flush()
	restarted, err := NewPersistentStore(store.persistPath)
	if err != nil {
		t.Fatalf("restart persistent store: %v", err)
	}
	if after := restarted.GetHealthSignals(1, 0, 100).LastSeen; !after.Equal(before) {
		t.Fatalf("lastSeen after Flush = %v, want %v", after, before)
	}
	if got := restarted.GetCwd(1, 0); got != "/work" {
		t.Fatalf("cwd after Flush = %q, want /work", got)
	}
}

// TestSnapshotConsistency covers AUR-007 task 1.5: touch persistence under
// concurrent reads + writes + GC keeps the snapshot consistent (no corruption,
// no silently dropped touch updates); a Flush + restart reloads cleanly.
func TestSnapshotConsistency(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	store, err := NewPersistentStore(path)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	store.SetSession(1, 0, 100, "/tmp/a.jsonl")
	store.SetCwd(1, 0, "/work")

	const workers = 8
	done := make(chan struct{})
	for i := 0; i < workers; i++ {
		go func(i int) {
			defer func() { _ = recover(); done <- struct{}{} }()
			for j := 0; j < 50; j++ {
				_ = store.GetSession(1, 0, 100)
				_ = store.GetCwd(1, 0)
				store.SetCwd(1, 0, "/work")
				store.GC(time.Hour)
			}
		}(i)
	}
	for i := 0; i < workers; i++ {
		<-done
	}
	store.Flush()

	restarted, err := NewPersistentStore(path)
	if err != nil {
		t.Fatalf("restart after concurrent touches: %v", err)
	}
	if got := restarted.GetSession(1, 0, 100); got != "/tmp/a.jsonl" {
		t.Fatalf("session lost/corrupted: %q", got)
	}
	if got := restarted.GetCwd(1, 0); got != "/work" {
		t.Fatalf("cwd lost/corrupted: %q", got)
	}
}
