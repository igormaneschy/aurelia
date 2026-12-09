package localrun

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestScanGeneratedFiles(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	mustWrite := func(rel string, mod time.Time) {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatalf("Chtimes: %v", err)
		}
	}
	mustWrite("novo.txt", now)
	mustWrite("sub/relatorio.md", now)
	mustWrite("antigo.txt", now.Add(-time.Hour))
	mustWrite("node_modules/skip.js", now)
	mustWrite(".env", now)
	mustWrite("uploads/entrada.pdf", now)
	if err := os.Symlink(filepath.Join(root, "novo.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Fatalf("Symlink: %v", err)
	}

	files := scanGeneratedFiles(root, now.Add(-time.Minute), "run-1")
	got := map[string]bool{}
	for _, file := range files {
		got[file.RelPath] = true
	}
	if !got["novo.txt"] || !got["sub/relatorio.md"] {
		t.Fatalf("missing generated files: %#v", got)
	}
	for _, unwanted := range []string{"antigo.txt", "node_modules/skip.js", ".env", "uploads/entrada.pdf", "link.txt"} {
		if got[unwanted] {
			t.Fatalf("unexpected file %q in %#v", unwanted, got)
		}
	}
}

func TestScanGeneratedFilesLimit(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	for i := 0; i < 25; i++ {
		path := filepath.Join(root, "file-"+string(rune('a'+i))+".txt")
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if err := os.Chtimes(path, now, now); err != nil {
			t.Fatalf("Chtimes: %v", err)
		}
	}
	files := scanGeneratedFiles(root, now.Add(-time.Minute), "run-1")
	if len(files) != maxGeneratedFiles {
		t.Fatalf("files = %d, want %d", len(files), maxGeneratedFiles)
	}
}
