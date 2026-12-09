package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDesktopTempDir(t *testing.T) {
	root := t.TempDir()
	t.Setenv(envKey, root)

	dir, err := DesktopTempDir(-9000001)
	if err != nil {
		t.Fatalf("DesktopTempDir: %v", err)
	}
	want := filepath.Join(root, "tmp", "desktop", "-9000001")
	if dir != want {
		t.Fatalf("dir = %q, want %q", dir, want)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("mode = %o, want 700", info.Mode().Perm())
	}
	again, err := DesktopTempDir(-9000001)
	if err != nil || again != dir {
		t.Fatalf("idempotent call = %q, %v", again, err)
	}
}
