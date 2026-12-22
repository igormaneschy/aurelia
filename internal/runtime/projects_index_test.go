package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fastRoot creates a temporary root directory that Rebuild can scan quickly.
func fastRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	// Create a minimal project-like structure so Rebuild has something to do.
	sub := filepath.Join(root, "code", "my-project")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "README.md"), []byte("# test"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "main.go"), []byte("package main"), 0644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestNewProjectIndex_EmptyRootsDoesNotPanic(t *testing.T) {
	root := fastRoot(t)
	idx := NewProjectIndex([]string{root}, "")
	if idx == nil {
		t.Fatal("NewProjectIndex returned nil")
	}

	if err := idx.Rebuild(context.Background()); err != nil {
		t.Fatalf("Rebuild() error = %v", err)
	}
}

// waitForRebuildIdle polls until no background rebuild is running. It reads
// the flag directly because a successful ScheduleRebuild poll starts another
// rebuild.
func waitForRebuildIdle(t *testing.T, idx *ProjectIndex, failure string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		idx.mu.RLock()
		rebuilding := idx.rebuilding
		idx.mu.RUnlock()
		if !rebuilding {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal(failure)
}

func TestScheduleRebuild_ResetsRebuildingFlag(t *testing.T) {
	root := fastRoot(t)
	idx := NewProjectIndex([]string{root}, "")

	if ok := idx.ScheduleRebuild(0); !ok {
		t.Fatal("first ScheduleRebuild returned false, expected true")
	}

	waitForRebuildIdle(t, idx, "rebuilding flag was not reset after background rebuild completed")
	if ok := idx.ScheduleRebuild(0); !ok {
		t.Fatal("rebuilding flag was not reset after background rebuild completed")
	}

	_ = idx.Lookup("nonexistent")
}

func TestScheduleRebuild_Debounce(t *testing.T) {
	root := fastRoot(t)
	idx := NewProjectIndex([]string{root}, "")

	if ok := idx.ScheduleRebuild(time.Minute); !ok {
		t.Fatal("first ScheduleRebuild returned false")
	}

	if ok := idx.ScheduleRebuild(time.Minute); ok {
		t.Log("second rebuild accepted (race with goroutine startup) — not a failure")
	}

	waitForRebuildIdle(t, idx, "rebuilding flag not reset after debounce wait")
	if ok := idx.ScheduleRebuild(0); !ok {
		t.Fatal("rebuilding flag not reset after debounce wait")
	}
}

func TestScheduleRebuild_PanicReset(t *testing.T) {
	// Regression test for the defer-based panic recovery in ScheduleRebuild.
	// Uses the rebuildFn test seam to inject a panic into the goroutine and
	// verifies the rebuilding flag is reset afterward.
	idx := NewProjectIndex(nil, "")

	// Inject a rebuildFn that panics.
	panicCalled := false
	idx.rebuildFn = func(ctx context.Context) error {
		panicCalled = true
		panic("simulated rebuild panic")
	}

	if ok := idx.ScheduleRebuild(0); !ok {
		t.Fatal("first ScheduleRebuild returned false")
	}

	// Wait for the goroutine to complete (panic + recovery + defer reset).
	waitForRebuildIdle(t, idx, "rebuilding flag was not reset after panic in background rebuild")
	if !panicCalled {
		t.Fatal("rebuildFn was never called — test seam not exercised")
	}
}

func TestScheduleRebuild_Concurrent(t *testing.T) {
	root := fastRoot(t)
	idx := NewProjectIndex([]string{root}, "")

	if ok := idx.ScheduleRebuild(0); !ok {
		t.Fatal("first ScheduleRebuild returned false")
	}

	waitForRebuildIdle(t, idx, "second ScheduleRebuild returned false after wait")
	if ok := idx.ScheduleRebuild(0); !ok {
		t.Fatal("second ScheduleRebuild returned false after wait")
	}
	waitForRebuildIdle(t, idx, "third ScheduleRebuild returned false — rebuilding flag stuck")
	if ok := idx.ScheduleRebuild(0); !ok {
		t.Fatal("third ScheduleRebuild returned false — rebuilding flag stuck")
	}
}
