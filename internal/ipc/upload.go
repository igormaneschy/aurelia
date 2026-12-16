package ipc

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	uploadTTL           = 10 * time.Minute
	maxTotalUploadBytes = 256 * 1024 * 1024
)

// UploadManager owns chunked attachment uploads on disk.
type UploadManager struct {
	dir     string
	mu      sync.Mutex
	uploads map[string]*pendingUpload
	total   int64
	now     func() time.Time
}

type pendingUpload struct {
	id        string
	name      string
	kind      string
	mediaType string
	path      string
	size      int64
	written   int64
	nextSeq   uint32
	file      *os.File
	createdAt time.Time
	done      bool
}

// Upload describes a finalized upload pulled out of the manager.
type Upload struct {
	ID        string
	Name      string
	Kind      string
	MediaType string
	Path      string
	Size      int64
}

// NewUploadManager creates the upload temp directory with private permissions.
func NewUploadManager(dir string) (*UploadManager, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create upload dir: %w", err)
	}
	return &UploadManager{
		dir:     dir,
		uploads: make(map[string]*pendingUpload),
		now:     time.Now,
	}, nil
}

// Dir returns the upload temp directory.
func (m *UploadManager) Dir() string {
	return m.dir
}

// Begin reserves an upload and returns its id.
func (m *UploadManager) Begin(name, kind, mediaType string, size int64) (string, error) {
	if size <= 0 || size > MaxAttachmentBytes {
		return "", fmt.Errorf("upload size %d outside 1..%d", size, MaxAttachmentBytes)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneLocked()

	if m.total+size > maxTotalUploadBytes {
		return "", fmt.Errorf("upload quota exceeded (%d + %d > %d)", m.total, size, maxTotalUploadBytes)
	}
	id, err := newUploadID()
	if err != nil {
		return "", err
	}
	file, err := os.CreateTemp(m.dir, "upload-*")
	if err != nil {
		return "", fmt.Errorf("create upload temp: %w", err)
	}
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		_ = os.Remove(file.Name())
		return "", fmt.Errorf("chmod upload temp: %w", err)
	}
	m.uploads[id] = &pendingUpload{
		id:        id,
		name:      name,
		kind:      kind,
		mediaType: mediaType,
		path:      file.Name(),
		size:      size,
		file:      file,
		createdAt: m.now(),
	}
	m.total += size
	return id, nil
}

// WriteChunk appends one chunk at the expected sequence.
func (m *UploadManager) WriteChunk(id string, seq uint32, data []byte) error {
	if len(data) == 0 || len(data) > MaxUploadChunkBytes {
		return fmt.Errorf("chunk length %d outside 1..%d", len(data), MaxUploadChunkBytes)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	pending := m.uploads[id]
	if pending == nil {
		return fmt.Errorf("upload %q not found", id)
	}
	if pending.done {
		return fmt.Errorf("upload %q already finished", id)
	}
	if pending.nextSeq == 0 {
		pending.nextSeq = 1
	}
	if seq != pending.nextSeq {
		return fmt.Errorf("upload %q chunk seq %d, want %d", id, seq, pending.nextSeq)
	}
	if pending.written+int64(len(data)) > pending.size {
		return fmt.Errorf("upload %q exceeds declared size %d", id, pending.size)
	}
	if _, err := pending.file.Write(data); err != nil {
		return fmt.Errorf("write upload chunk: %w", err)
	}
	pending.written += int64(len(data))
	pending.nextSeq++
	return nil
}

// Finish validates and closes an upload, returning its metadata.
func (m *UploadManager) Finish(id string) (Upload, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	pending := m.uploads[id]
	if pending == nil {
		return Upload{}, fmt.Errorf("upload %q not found", id)
	}
	if pending.done {
		return Upload{}, fmt.Errorf("upload %q already finished", id)
	}
	if pending.written != pending.size {
		return Upload{}, fmt.Errorf("upload %q has %d of %d bytes", id, pending.written, pending.size)
	}
	if err := pending.file.Sync(); err != nil {
		return Upload{}, fmt.Errorf("sync upload: %w", err)
	}
	if err := pending.file.Close(); err != nil {
		return Upload{}, fmt.Errorf("close upload: %w", err)
	}
	pending.file = nil
	pending.done = true
	return Upload{
		ID:        pending.id,
		Name:      pending.name,
		Kind:      pending.kind,
		MediaType: pending.mediaType,
		Path:      pending.path,
		Size:      pending.size,
	}, nil
}

// Get returns metadata for a finished upload without consuming it. Callers
// that copy the temp file before conversion must still Take it afterwards.
func (m *UploadManager) Get(id string) (Upload, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	pending := m.uploads[id]
	if pending == nil {
		return Upload{}, fmt.Errorf("upload %q not found", id)
	}
	if !pending.done {
		return Upload{}, fmt.Errorf("upload %q is not finished", id)
	}
	return Upload{
		ID:        pending.id,
		Name:      pending.name,
		Kind:      pending.kind,
		MediaType: pending.mediaType,
		Path:      pending.path,
		Size:      pending.size,
	}, nil
}

// Take removes a finished upload from the manager and returns its file path.
// The caller owns the returned file and must remove it.
func (m *UploadManager) Take(id string) (Upload, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	pending := m.uploads[id]
	if pending == nil {
		return Upload{}, fmt.Errorf("upload %q not found", id)
	}
	if !pending.done {
		return Upload{}, fmt.Errorf("upload %q is not finished", id)
	}
	delete(m.uploads, id)
	m.total -= pending.size
	return Upload{
		ID:        pending.id,
		Name:      pending.name,
		Kind:      pending.kind,
		MediaType: pending.mediaType,
		Path:      pending.path,
		Size:      pending.size,
	}, nil
}

// Abort removes an upload and its temp file.
func (m *UploadManager) Abort(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.abortLocked(id)
}

func (m *UploadManager) abortLocked(id string) error {
	pending := m.uploads[id]
	if pending == nil {
		return nil
	}
	if pending.file != nil {
		_ = pending.file.Close()
	}
	_ = os.Remove(pending.path)
	delete(m.uploads, id)
	m.total -= pending.size
	return nil
}

// Prune removes expired uploads; it is called before every Begin.
func (m *UploadManager) Prune() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneLocked()
}

func (m *UploadManager) pruneLocked() {
	cutoff := m.now().Add(-uploadTTL)
	for id, pending := range m.uploads {
		if pending.createdAt.Before(cutoff) {
			_ = m.abortLocked(id)
		}
	}
}

// Close aborts every pending upload.
func (m *UploadManager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id := range m.uploads {
		_ = m.abortLocked(id)
	}
}

func newUploadID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate upload id: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

// UploadTempDir returns the conventional upload directory next to the socket.
func UploadTempDir(socketPath string) string {
	return filepath.Join(filepath.Dir(socketPath), "tmp", "uploads")
}
