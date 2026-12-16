package localrun

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/ipc"
)

func TestRunLastMessageBodyUsesFinalMessage(t *testing.T) {
	now := time.Now()
	r := newRun("run-1", 1, 0, 2, "req", 32, func() time.Time { return now })
	r.append(ipc.IPCEvent{Type: ipc.EventTypeStreamChunk, Body: "parcial"})
	r.append(ipc.IPCEvent{Type: ipc.EventTypeMessage, Body: "resposta final"})
	r.append(ipc.IPCEvent{Type: ipc.EventTypeStreamEnd, Done: true})
	if got := r.lastMessageBody(); got != "resposta final" {
		t.Fatalf("lastMessageBody() = %q, want final message", got)
	}
}

func TestMentionedGeneratedFilesExtractsWorkspacePaths(t *testing.T) {
	root := t.TempDir()
	inside := filepath.Join(root, "snapshot.jpg")
	if err := os.WriteFile(inside, []byte("jpeg-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(root, "id_rsa")
	if err := os.WriteFile(secret, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	outsideDir := t.TempDir()
	outside := filepath.Join(outsideDir, "fora.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link.txt")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	text := "Segue `" + inside + "` e ignore " + secret + " e " + outside + " e " + link + "."
	generatedAt := time.Date(2026, 12, 16, 11, 5, 20, 0, time.UTC)
	files := mentionedGeneratedFiles(root, text, "run-1", generatedAt)
	if len(files) != 1 {
		t.Fatalf("files = %#v, want only the workspace snapshot", files)
	}
	got := files[0]
	if got.Path != inside || got.Name != "snapshot.jpg" || got.RelPath != "snapshot.jpg" {
		t.Fatalf("file = %#v, want snapshot.jpg under root", got)
	}
	if got.RunID != "run-1" || got.Size != int64(len("jpeg-bytes")) {
		t.Fatalf("metadata = %#v", got)
	}
	if got.ModTime != generatedAt.Format(time.RFC3339) {
		t.Fatalf("mod_time = %q, want run time %q", got.ModTime, generatedAt.Format(time.RFC3339))
	}
}
