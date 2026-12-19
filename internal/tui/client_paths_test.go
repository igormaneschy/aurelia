package tui

import (
	"path/filepath"
	"runtime"
	"testing"
)

func isolateTUIHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return home
}

func expectedClientStateDir(home string) string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "Aurelia")
	}
	return filepath.Join(home, ".aurelia")
}

func TestTUIPrefsPathUsesClientStateDir(t *testing.T) {
	home := isolateTUIHome(t)

	got := defaultTUIPrefsPath()
	want := filepath.Join(expectedClientStateDir(home), "tui_prefs.json")
	if got != want {
		t.Fatalf("defaultTUIPrefsPath() = %q, want %q", got, want)
	}
}

func TestInputHistoryPathUsesClientStateDir(t *testing.T) {
	home := isolateTUIHome(t)

	got := defaultInputHistoryPath()
	want := filepath.Join(expectedClientStateDir(home), "tui_history.json")
	if got != want {
		t.Fatalf("defaultInputHistoryPath() = %q, want %q", got, want)
	}
}
