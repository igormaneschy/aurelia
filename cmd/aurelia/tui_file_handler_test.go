package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/ipc"
	"github.com/igormaneschy/aurelia/internal/observability"
	"github.com/igormaneschy/aurelia/internal/projectbinding"
	"github.com/igormaneschy/aurelia/internal/runlog"
	"github.com/igormaneschy/aurelia/internal/runtime"
)

func bindProject(t *testing.T, a *app, chatID int64, cwd string) {
	t.Helper()
	if err := a.bindings.Set(context.Background(), projectbinding.ProjectBinding{
		Key:         projectbinding.ConversationKey{ChatID: chatID, ThreadID: 0},
		CWD:         cwd,
		ProjectSlug: "test",
		Source:      projectbinding.BindingManual,
	}); err != nil {
		t.Fatalf("bind project: %v", err)
	}
}

func downloadEvents(t *testing.T, a *app, ctx context.Context, chatID int64, path string) ([]ipc.IPCEvent, error) {
	t.Helper()
	emitter := &testEmit{}
	err := handleTUIFileDownload(ctx, a, ipc.IPCMessage{
		Type:   ipc.MsgTypeFileDownload,
		ChatID: chatID,
		Path:   path,
	}, emitter.emit)
	return emitter.events, err
}

func TestTUIFileDownload(t *testing.T) {
	a, ctx, cleanup := testApp(t)
	defer cleanup()

	project := t.TempDir()
	bindProject(t, a, 42, project)
	path := filepath.Join(project, "relatorio.md")
	content := []byte("conteudo gerado")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}

	events, err := downloadEvents(t, a, ctx, 42, path)
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	if len(events) < 3 || events[0].Type != ipc.EventTypeFileStart || events[len(events)-1].Type != ipc.EventTypeFileEnd {
		t.Fatalf("events = %#v", events)
	}
	var data []byte
	for _, event := range events {
		if event.Type != ipc.EventTypeFileChunk {
			continue
		}
		var chunk ipc.FileChunkPayload
		if err := json.Unmarshal([]byte(event.Body), &chunk); err != nil {
			t.Fatalf("decode chunk: %v", err)
		}
		decoded, err := base64.StdEncoding.DecodeString(chunk.Data)
		if err != nil {
			t.Fatalf("decode base64: %v", err)
		}
		data = append(data, decoded...)
	}
	if string(data) != string(content) {
		t.Fatalf("downloaded = %q, want %q", data, content)
	}
}

func TestTUIFileDownloadRejectsOutsideRoot(t *testing.T) {
	a, ctx, cleanup := testApp(t)
	defer cleanup()

	project := t.TempDir()
	bindProject(t, a, 42, project)
	events, err := downloadEvents(t, a, ctx, 42, "/etc/passwd")
	if err != nil {
		t.Fatalf("download returned transport error: %v", err)
	}
	if len(events) == 0 || events[0].Type != ipc.EventTypeError {
		t.Fatalf("events = %#v, want error", events)
	}
	if !strings.Contains(events[0].Error, "fora do projeto") {
		t.Fatalf("error = %q", events[0].Error)
	}
}

func TestTUIFileDownloadRejectsSymlink(t *testing.T) {
	a, ctx, cleanup := testApp(t)
	defer cleanup()

	project := t.TempDir()
	bindProject(t, a, 42, project)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(project, "link.txt")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	events, err := downloadEvents(t, a, ctx, 42, link)
	if err != nil {
		t.Fatalf("download returned transport error: %v", err)
	}
	if len(events) == 0 || events[0].Type != ipc.EventTypeError {
		t.Fatalf("events = %#v, want error", events)
	}
}

func TestTUIFileList(t *testing.T) {
	a, ctx, cleanup := testApp(t)
	defer cleanup()

	store, err := runlog.NewSQLiteStore(filepath.Join(t.TempDir(), "runlog.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()
	a.runLog = store
	project := t.TempDir()
	bindProject(t, a, 42, project)

	if err := store.Start(ctx, runlog.RunRecord{
		RunID: "run-list", ChatID: 42, RequestID: "req-list",
		CWD: project, Status: runlog.RunRunning, StartedAt: time.Now(),
	}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	file := ipc.GeneratedFile{Path: filepath.Join(project, "relatorio.md"), RelPath: "relatorio.md", Name: "relatorio.md", Size: 10, RunID: "run-list"}
	if err := os.WriteFile(file.Path, []byte("1234567890"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	metadata, _ := json.Marshal(file)
	if err := store.RecordEvent(ctx, runlog.RunEvent{
		RunID: "run-list", Phase: observability.PhaseFileGenerated, Message: file.Name, MetadataJSON: string(metadata),
	}); err != nil {
		t.Fatalf("RecordEvent: %v", err)
	}

	emitter := &testEmit{}
	if err := handleTUIFileList(ctx, a, ipc.IPCMessage{
		Type: ipc.MsgTypeFileList, ChatID: 42,
	}, emitter.emit); err != nil {
		t.Fatalf("list files: %v", err)
	}
	if len(emitter.events) < 2 || emitter.events[0].Type != ipc.EventTypeFileList {
		t.Fatalf("events = %#v", emitter.events)
	}
	var files []ipc.GeneratedFile
	if err := json.Unmarshal([]byte(emitter.events[0].Body), &files); err != nil {
		t.Fatalf("decode files: %v", err)
	}
	if len(files) != 1 || files[0].Path != file.Path {
		t.Fatalf("files = %#v", files)
	}
}

func TestTUIFileListSkipsDeletedFiles(t *testing.T) {
	a, ctx, cleanup := testApp(t)
	defer cleanup()

	store, err := runlog.NewSQLiteStore(filepath.Join(t.TempDir(), "runlog.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()
	a.runLog = store
	project := t.TempDir()
	bindProject(t, a, 42, project)
	if err := store.Start(ctx, runlog.RunRecord{
		RunID: "run-deleted", ChatID: 42, RequestID: "req-deleted",
		CWD: project, Status: runlog.RunRunning, StartedAt: time.Now(),
	}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	file := ipc.GeneratedFile{Path: filepath.Join(project, "sumiu.md"), Name: "sumiu.md", Size: 10, RunID: "run-deleted"}
	metadata, _ := json.Marshal(file)
	if err := store.RecordEvent(ctx, runlog.RunEvent{
		RunID: "run-deleted", Phase: observability.PhaseFileGenerated, Message: file.Name, MetadataJSON: string(metadata),
	}); err != nil {
		t.Fatalf("RecordEvent: %v", err)
	}

	emitter := &testEmit{}
	if err := handleTUIFileList(ctx, a, ipc.IPCMessage{
		Type: ipc.MsgTypeFileList, ChatID: 42,
	}, emitter.emit); err != nil {
		t.Fatalf("list files: %v", err)
	}
	var files []ipc.GeneratedFile
	if err := json.Unmarshal([]byte(emitter.events[0].Body), &files); err != nil {
		t.Fatalf("decode files: %v", err)
	}
	if len(files) != 0 {
		t.Fatalf("files = %#v, want deleted file skipped", files)
	}
}

func TestTUIFileDownloadDesktopTempRoot(t *testing.T) {
	root := t.TempDir()
	t.Setenv("AURELIA_HOME", root)
	a, ctx, cleanup := testApp(t)
	defer cleanup()

	dir, err := runtime.DesktopTempDir(ipc.ReservedTUIChatID)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "temp.txt")
	if err := os.WriteFile(path, []byte("temp"), 0o600); err != nil {
		t.Fatal(err)
	}
	events, err := downloadEvents(t, a, ctx, ipc.ReservedTUIChatID, path)
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	if len(events) < 3 || events[len(events)-1].Type != ipc.EventTypeFileEnd {
		t.Fatalf("events = %#v", events)
	}
}
