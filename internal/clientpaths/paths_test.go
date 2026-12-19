package clientpaths

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDefaultSocketPathFor(t *testing.T) {
	home := "/Users/example"
	if got, want := DefaultSocketPathFor(home, "darwin"), "/Users/example/Library/Application Support/Aurelia/nas.sock"; got != want {
		t.Errorf("darwin socket = %q, want %q", got, want)
	}
	if got, want := DefaultSocketPathFor(home, "linux"), "/Users/example/.aurelia/aurelia.sock"; got != want {
		t.Errorf("linux socket = %q, want %q", got, want)
	}
}

func TestMacSocketPathIsPersistentAndStaysUnder104Bytes(t *testing.T) {
	got := DefaultSocketPathFor("/Users/igormaneschy", "darwin")
	if len(got) >= 104 {
		t.Fatalf("macOS socket path is %d bytes (>=104): %q", len(got), got)
	}
	if !strings.HasSuffix(got, "/Library/Application Support/Aurelia/nas.sock") {
		t.Fatalf("unexpected macOS socket suffix: %q", got)
	}
	if strings.Contains(got, "/Library/Caches/") {
		t.Fatalf("macOS socket must not live in Caches: %q", got)
	}
}

func TestStateDirFor(t *testing.T) {
	home := "/Users/example"
	if got, want := StateDirFor(home, "darwin"), "/Users/example/Library/Application Support/Aurelia"; got != want {
		t.Errorf("darwin state dir = %q, want %q", got, want)
	}
	if got, want := StateDirFor(home, "linux"), "/Users/example/.aurelia"; got != want {
		t.Errorf("linux state dir = %q, want %q", got, want)
	}
}

func TestTempDirFor(t *testing.T) {
	home := "/Users/example"
	if got, want := TempDirFor(home, "darwin"), "/Users/example/Library/Caches/Aurelia"; got != want {
		t.Errorf("darwin temp dir = %q, want %q", got, want)
	}
	if got := TempDirFor(home, "linux"); got != "" {
		t.Errorf("linux temp dir = %q, want empty (system temp)", got)
	}
}

func TestSocketPathHonorsOverride(t *testing.T) {
	t.Setenv("AURELIA_IPC_SOCKET", "/custom/client.sock")
	got, err := SocketPath()
	if err != nil {
		t.Fatalf("SocketPath error: %v", err)
	}
	if got != "/custom/client.sock" {
		t.Fatalf("SocketPath = %q, want override", got)
	}
}

func TestSocketPathUsesHomeAndGOOS(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AURELIA_IPC_SOCKET", "")
	got, err := SocketPath()
	if err != nil {
		t.Fatalf("SocketPath error: %v", err)
	}
	want := DefaultSocketPathFor(home, runtime.GOOS)
	if got != want {
		t.Fatalf("SocketPath = %q, want %q", got, want)
	}
}

func TestStateDirUsesHomeAndGOOS(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	got, err := StateDir()
	if err != nil {
		t.Fatalf("StateDir error: %v", err)
	}
	want := StateDirFor(home, runtime.GOOS)
	if got != want {
		t.Fatalf("StateDir = %q, want %q", got, want)
	}
}

func TestTempDirCreatesPrivateMacCacheDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	got, err := TempDir()
	if err != nil {
		t.Fatalf("TempDir error: %v", err)
	}
	if runtime.GOOS != "darwin" {
		if got != os.TempDir() {
			t.Fatalf("TempDir = %q, want system temp %q", got, os.TempDir())
		}
		return
	}
	want := filepath.Join(home, "Library", "Caches", "Aurelia")
	if got != want {
		t.Fatalf("TempDir = %q, want %q", got, want)
	}
	info, err := os.Stat(got)
	if err != nil {
		t.Fatalf("TempDir not created: %v", err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("TempDir mode = %o, want 700", info.Mode().Perm())
	}
}
