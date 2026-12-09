package ipc

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestUploadChunkedRoundTrip(t *testing.T) {
	manager, err := NewUploadManager(t.TempDir())
	if err != nil {
		t.Fatalf("NewUploadManager: %v", err)
	}
	defer manager.Close()

	id, err := manager.Begin("report.pdf", "document", "application/pdf", 5)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if err := manager.WriteChunk(id, 1, []byte("hello")); err != nil {
		t.Fatalf("WriteChunk: %v", err)
	}
	if _, err := manager.Finish(id); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	upload, err := manager.Take(id)
	if err != nil {
		t.Fatalf("Take: %v", err)
	}
	defer os.Remove(upload.Path)
	data, err := os.ReadFile(upload.Path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(data) != "hello" {
		t.Fatalf("file = %q, want hello", data)
	}
}

func TestUploadRejectsOversize(t *testing.T) {
	manager, err := NewUploadManager(t.TempDir())
	if err != nil {
		t.Fatalf("NewUploadManager: %v", err)
	}
	defer manager.Close()
	id, err := manager.Begin("small.bin", "document", "application/octet-stream", 4)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if err := manager.WriteChunk(id, 1, []byte("hello")); err == nil {
		t.Fatal("WriteChunk accepted a chunk larger than the declared size")
	}
}

func TestUploadRejectsBadSeq(t *testing.T) {
	manager, err := NewUploadManager(t.TempDir())
	if err != nil {
		t.Fatalf("NewUploadManager: %v", err)
	}
	defer manager.Close()
	id, err := manager.Begin("small.bin", "document", "application/octet-stream", 10)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if err := manager.WriteChunk(id, 2, []byte("hello")); err == nil {
		t.Fatal("WriteChunk accepted an out-of-order sequence")
	}
}

func TestUploadQuota(t *testing.T) {
	manager, err := NewUploadManager(t.TempDir())
	if err != nil {
		t.Fatalf("NewUploadManager: %v", err)
	}
	defer manager.Close()
	for i := 0; i < 10; i++ {
		if _, err := manager.Begin("large.bin", "document", "application/octet-stream", MaxAttachmentBytes); err != nil {
			t.Fatalf("Begin %d: %v", i, err)
		}
	}
	if _, err := manager.Begin("over.bin", "document", "application/octet-stream", MaxAttachmentBytes); err == nil {
		t.Fatal("Begin accepted an upload over the total quota")
	}
}

func TestUploadHandlers(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "u.sock")
	server, err := NewServer(socketPath)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer server.EnsureClose()
	server.Start()

	client := NewClient(socketPath)
	ctx := context.Background()

	reader, err := client.Send(ctx, IPCMessage{
		Type: MsgTypeUploadBegin,
		Name: "hello.txt",
		Kind: "document",
		Size: 5,
	})
	if err != nil {
		t.Fatalf("Send begin: %v", err)
	}
	event, err := reader.Read()
	if err != nil {
		t.Fatalf("Read begin: %v", err)
	}
	_ = reader.Close()
	if event.Type != EventTypeUploadStarted {
		t.Fatalf("begin event = %q, want upload_started", event.Type)
	}
	var started UploadStartedPayload
	if err := json.Unmarshal([]byte(event.Body), &started); err != nil {
		t.Fatalf("decode started: %v", err)
	}

	reader, err = client.Send(ctx, IPCMessage{
		Type:     MsgTypeUploadChunk,
		UploadID: started.UploadID,
		Seq:      1,
		Data:     base64.StdEncoding.EncodeToString([]byte("hello")),
	})
	if err != nil {
		t.Fatalf("Send chunk: %v", err)
	}
	event, err = reader.Read()
	if err != nil {
		t.Fatalf("Read chunk: %v", err)
	}
	_ = reader.Close()
	if event.Type != EventTypeUploadAck {
		t.Fatalf("chunk event = %q, want upload_ack", event.Type)
	}

	reader, err = client.Send(ctx, IPCMessage{
		Type:     MsgTypeUploadEnd,
		UploadID: started.UploadID,
	})
	if err != nil {
		t.Fatalf("Send end: %v", err)
	}
	event, err = reader.Read()
	if err != nil {
		t.Fatalf("Read end: %v", err)
	}
	_ = reader.Close()
	if event.Type != EventTypeUploadCompleted {
		t.Fatalf("end event = %q, want upload_completed", event.Type)
	}

	upload, err := server.Uploads.Take(started.UploadID)
	if err != nil {
		t.Fatalf("Take: %v", err)
	}
	defer os.Remove(upload.Path)
	data, err := os.ReadFile(upload.Path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(data) != "hello" {
		t.Fatalf("uploaded file = %q, want hello", data)
	}
}
