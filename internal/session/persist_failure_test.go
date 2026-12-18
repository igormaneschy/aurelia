package session

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A disk-backed store cannot return persistence errors from its fire-and-forget
// mutators. Failures must be logged and leave the in-memory state usable, with
// touchDirty set so Flush can retry once the path becomes writable.
func TestStoreMutationPersistFailureLogsAndRetriesOnFlush(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("create blocking file: %v", err)
	}

	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(old) })

	store := NewStore()
	store.persistPath = filepath.Join(blocker, "sessions.json")
	store.Set(7, 0, "sess-retry.jsonl")
	store.SetCwd(7, 0, "/work")

	if got := store.Get(7, 0); got != "sess-retry.jsonl" {
		t.Fatalf("in-memory session = %q, want sess-retry.jsonl despite persist failure", got)
	}
	if got := store.GetCwd(7, 0); got != "/work" {
		t.Fatalf("in-memory cwd = %q, want /work despite persist failure", got)
	}
	if !strings.Contains(logs.String(), "failed to persist session snapshot") {
		t.Fatalf("persist failure was not logged: %q", logs.String())
	}

	store.persistPath = filepath.Join(dir, "sessions.json")
	store.Flush()
	restored, err := NewPersistentStore(store.persistPath)
	if err != nil {
		t.Fatalf("restore after retry: %v", err)
	}
	if got := restored.Get(7, 0); got != "sess-retry.jsonl" {
		t.Fatalf("restored session after retry = %q, want sess-retry.jsonl", got)
	}
	if got := restored.GetCwd(7, 0); got != "/work" {
		t.Fatalf("restored cwd after retry = %q, want /work", got)
	}
}

func TestStoreClearPersistFailureKeepsInMemorySemantics(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("create blocking file: %v", err)
	}
	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(old) })

	store := NewStore()
	store.Set(9, 0, "sess-9.jsonl")
	store.SetCwd(9, 0, "/repo")
	store.persistPath = filepath.Join(blocker, "sessions.json")

	store.ClearSession(9, 0)
	if got := store.Get(9, 0); got != "" {
		t.Fatalf("ClearSession left in-memory session %q", got)
	}
	if got := store.GetCwd(9, 0); got != "/repo" {
		t.Fatalf("ClearSession changed cwd = %q, want /repo", got)
	}
	store.Clear(9, 0)
	if got := store.GetCwd(9, 0); got != "" {
		t.Fatalf("Clear left in-memory cwd %q", got)
	}
	if strings.Count(logs.String(), "failed to persist session snapshot") < 2 {
		t.Fatalf("Clear persistence failures were not logged: %q", logs.String())
	}
}
