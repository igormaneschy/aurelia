// Package ipc implements the IPC layer between the Aurelia daemon (aureliad)
// and the TUI client (aurelia-tui). Communication is over a Unix socket
// using newline-delimited JSON (JSON lines) for streaming responses.
package ipc

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// DefaultSocketName is the default basename for the Unix socket file.
const DefaultSocketName = "aurelia.sock"

// MaxMessageTextLength is the maximum allowed length for IPCMessage.Text.
const MaxMessageTextLength = 4000

// MaxRequestIDLength is the maximum allowed length for IPCMessage.RequestID.
const MaxRequestIDLength = 64

// MaxCapabilities bounds the optional capability list sent by a client.
const MaxCapabilities = 8

// MaxCapabilityLength bounds one capability token.
const MaxCapabilityLength = 32

// MaxRunIDLength bounds a local-run identifier.
const MaxRunIDLength = 64

// MaxUploadChunkBytes is the maximum raw chunk size for a chunked upload.
// Base64 encoding keeps the JSON line below the 64 KiB server scanner limit.
const MaxUploadChunkBytes = 32 * 1024

// MaxUploadChunkEncodedBytes bounds the base64 chunk field.
const MaxUploadChunkEncodedBytes = 48 * 1024

// MaxDownloadBytes is the maximum generated file size streamed to the desktop.
const MaxDownloadBytes = 100 * 1024 * 1024

// FileChunkBytes is the raw chunk size for a file download.
const FileChunkBytes = 32 * 1024

// MaxUploadIDLength bounds a chunked upload identifier.
const MaxUploadIDLength = 64

// MaxUploadNameLength bounds the original attachment name metadata.
const MaxUploadNameLength = 255

// ReservedTUIChatID is the reserved chat ID for the default TUI local DM
// conversation. This negative ID is in a namespace separate from Telegram's
// positive chat IDs.
const ReservedTUIChatID int64 = -9000001

// ReservedTUIChatIDFloor is the most negative chat ID reserved for TUI local
// sessions. Together with ReservedTUIChatID, this defines the TUI local
// namespace: [-9000009, -9000001] — 9 slots for named local sessions.
// ReservedTUIChatID (-9000001) is the default DM; -9000002..-9000009 are
// available for user-named sessions (e.g. "tui:work", "tui:research").
const ReservedTUIChatIDFloor int64 = -9000009

// IsReservedTUIID returns true if the chat ID is in the reserved TUI local
// namespace [ReservedTUIChatIDFloor, ReservedTUIChatID].
func IsReservedTUIID(chatID int64) bool {
	return chatID <= ReservedTUIChatID && chatID >= ReservedTUIChatIDFloor
}

// IsDefaultTUISession returns true if the chat ID is the default TUI DM.
func IsDefaultTUISession(chatID int64) bool {
	return chatID == ReservedTUIChatID
}

// DefaultSocketPath returns the daemon bind socket path under the Aurelia
// data directory (~/.aurelia). Client socket selection (including the macOS
// tunnel path and AURELIA_IPC_SOCKET override) is owned by
// internal/clientpaths so the daemon bind is never redirected by client env.
func DefaultSocketPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("get home dir: %w", err)
	}
	return filepath.Join(home, ".aurelia", DefaultSocketName), nil
}

// IPC message types sent from client to server.
const (
	// MsgTypeSend sends a chat message to the daemon for processing.
	MsgTypeSend = "send"
	// MsgTypeSubscribe subscribes to events for a given chat/thread.
	MsgTypeSubscribe = "subscribe"
	// MsgTypeCommand sends a command (e.g. "/cwd", "/status") to the daemon.
	MsgTypeCommand = "command"
	// MsgTypeHistory requests recent UI-safe transcript messages for the TUI.
	MsgTypeHistory = "history"
	// MsgTypeSessions requests the list of TUI local sessions.
	MsgTypeSessions = "sessions"
	// MsgTypeSessionCreate creates a new TUI local session with a name.
	// The daemon assigns a ChatID from the reserved range.
	MsgTypeSessionCreate = "session_create"
	// MsgTypeSessionOpen opens/switches to an existing TUI local session.
	// The ChatID field selects the session to activate.
	MsgTypeSessionOpen = "session_open"
	// MsgTypeSessionDelete removes a TUI local session.
	MsgTypeSessionDelete = "session_delete"
	// MsgTypeSessionRename renames a TUI local session.
	MsgTypeSessionRename = "session_rename"
	// MsgTypeProjectState requests a full project state snapshot for the panel.
	MsgTypeProjectState = "project_state"
	// MsgTypeModels requests the full PI model catalog for the TUI wizard.
	MsgTypeModels = "models"
	// MsgTypeRunList lists active and recent runs for a local session.
	MsgTypeRunList = "run_list"
	// MsgTypeRunAttach attaches to a run and streams missing events after AfterSeq.
	MsgTypeRunAttach = "run_attach"
	// MsgTypeRunCancel cancels the active run of a local session.
	MsgTypeRunCancel = "run_cancel"
	// MsgTypeUploadBegin starts a chunked attachment upload.
	MsgTypeUploadBegin = "upload_begin"
	// MsgTypeUploadChunk writes one base64 chunk.
	MsgTypeUploadChunk = "upload_chunk"
	// MsgTypeUploadEnd finalizes a chunked upload.
	MsgTypeUploadEnd = "upload_end"
	// MsgTypeUploadAbort discards a chunked upload.
	MsgTypeUploadAbort = "upload_abort"
	// MsgTypeFileDownload requests a generated file by daemon path.
	MsgTypeFileDownload = "file_download"
	// MsgTypeFileList lists generated files persisted for a session.
	MsgTypeFileList = "file_list"
)

// IPC event types sent from server to client.
const (
	// EventTypeMessage is a full (non-streamed) response message.
	EventTypeMessage = "message"
	// EventTypeStreamChunk is a single chunk of a streaming response.
	EventTypeStreamChunk = "stream_chunk"
	// EventTypeStreamEnd signals the end of a streaming response.
	EventTypeStreamEnd = "stream_end"
	// EventTypeError signals an error from the daemon.
	EventTypeError = "error"
	// EventTypeAck is an acknowledgement that a message was received.
	EventTypeAck = "ack"
	// EventTypeHistory returns JSON-encoded history messages in Body.
	EventTypeHistory = "history"
	// EventTypeSessions returns JSON-encoded session list in Body.
	EventTypeSessions = "sessions"
	// EventTypeSessionCreated returns JSON-encoded created session in Body.
	EventTypeSessionCreated = "session_created"
	// EventTypeSessionOpened returns JSON-encoded opened session in Body.
	EventTypeSessionOpened = "session_opened"
	// EventTypeSessionDeleted confirms a session was deleted.
	EventTypeSessionDeleted = "session_deleted"
	// EventTypeSessionRenamed confirms a session was renamed.
	EventTypeSessionRenamed = "session_renamed"
	// EventTypeProjectState returns the project state snapshot JSON in Body.
	EventTypeProjectState = "project_state"
	// EventTypeModels returns JSON-encoded []TUIModelEntry in Body.
	EventTypeModels = "models"
	// EventTypeProgress returns a JSON-encoded ProgressPayload in Body.
	// Carries surface-neutral run progress so the TUI can update its visual
	// indicator without technical markers polluting the transcript.
	EventTypeProgress = "progress"
	// EventTypeRunState reports the lifecycle state of a local run.
	EventTypeRunState = "run_state"
	// EventTypeRunList returns a JSON-encoded []localrun.RunInfo in Body.
	EventTypeRunList = "run_list"
	// EventTypeRunGap reports that a reattaching client missed buffered events.
	EventTypeRunGap = "run_gap"
	// EventTypeCommandResult returns a structured command payload in Body.
	EventTypeCommandResult = "command_result"
	// EventTypeUploadStarted confirms an upload and returns its id.
	EventTypeUploadStarted = "upload_started"
	// EventTypeUploadAck confirms one uploaded chunk.
	EventTypeUploadAck = "upload_ack"
	// EventTypeUploadCompleted confirms a finalized upload.
	EventTypeUploadCompleted = "upload_completed"
	// EventTypeUploadAborted confirms an aborted upload.
	EventTypeUploadAborted = "upload_aborted"
	// EventTypeFile announces a file generated by a local run.
	EventTypeFile = "file"
	// EventTypeFileStart starts a streamed file download.
	EventTypeFileStart = "file_start"
	// EventTypeFileChunk carries one base64 chunk of a file download.
	EventTypeFileChunk = "file_chunk"
	// EventTypeFileEnd terminates a file download.
	EventTypeFileEnd = "file_end"
	// EventTypeFileList returns a JSON-encoded []GeneratedFile in Body.
	EventTypeFileList = "file_list"
)

// TUIModelEntry is a provider/model pair for the TUI model wizard catalog.
type TUIModelEntry struct {
	Provider string `json:"provider"`
	ID       string `json:"id"`
}

// MaxImageCount is the maximum number of images per message.
const MaxImageCount = 10

// MaxTotalImageBytes is the maximum total size of all images (15 MB).
const MaxTotalImageBytes = 15 * 1024 * 1024

// MaxAttachmentCount is the maximum number of document attachments per message.
const MaxAttachmentCount = 10

// MaxAttachmentBytes is the maximum file size for a single attachment (25 MB).
const MaxAttachmentBytes = 25 * 1024 * 1024

// MaxTotalAttachmentBytes is the maximum total size of all attachments (100 MB).
const MaxTotalAttachmentBytes = 100 * 1024 * 1024

// IPCImage represents an image sent from the TUI to the daemon.
// The TUI sends file paths (not base64) because the daemon reads files
// from the local filesystem and base64-encodes them for the bridge.
type IPCImage struct {
	// UploadID references a finalized chunked upload.
	UploadID string `json:"upload_id,omitempty"`
	// Path is the filesystem path to the image file (preferred for local IPC).
	Path string `json:"path,omitempty"`
	// Data is base64-encoded image data (fallback; not used in MVP).
	Data string `json:"data,omitempty"`
	// MediaType is the MIME type (e.g. "image/png", "image/jpeg").
	MediaType string `json:"media_type"`
}

// IPCAttachment represents a document file attached to a TUI message.
// The TUI sends a filesystem path; the daemon copies the file into
// <cwd>/uploads/ before forwarding the message to the pipeline.
type IPCAttachment struct {
	// UploadID references a finalized chunked upload.
	UploadID string `json:"upload_id,omitempty"`
	// Path is the absolute filesystem path to the document file.
	Path string `json:"path,omitempty"`
	// Name is an optional display name (defaults to basename of Path).
	Name string `json:"name,omitempty"`
}

// IPCMessage is sent from the TUI client to the daemon.
type IPCMessage struct {
	Type     string `json:"type"`
	ChatID   int64  `json:"chat_id,omitempty"`
	ThreadID int64  `json:"thread_id,omitempty"`
	UserID   int64  `json:"user_id,omitempty"`
	Text     string `json:"text,omitempty"`
	// Capabilities declares optional protocol features supported by the
	// client. Unknown entries are ignored; an empty list preserves the
	// pre-capability behavior.
	Capabilities []string `json:"capabilities,omitempty"`
	// RunID identifies a local run for run_attach/run_cancel.
	RunID string `json:"run_id,omitempty"`
	// AfterSeq asks run_attach to start after the given event sequence.
	AfterSeq uint64 `json:"after_seq,omitempty"`
	// UploadID identifies an upload for upload_chunk/upload_end/upload_abort.
	UploadID string `json:"upload_id,omitempty"`
	// Seq is the 1-based chunk sequence for upload_chunk.
	Seq uint32 `json:"seq,omitempty"`
	// Name, MediaType, Kind and Size describe an upload_begin request.
	Name      string `json:"name,omitempty"`
	MediaType string `json:"media_type,omitempty"`
	Kind      string `json:"kind,omitempty"`
	Size      int64  `json:"size,omitempty"`
	// Data carries one base64 chunk for upload_chunk.
	Data string `json:"data,omitempty"`
	// Path is the daemon path used by file_download.
	Path string `json:"path,omitempty"`
	// Images are optional image attachments for the message.
	Images []IPCImage `json:"images,omitempty"`
	// Attachments are optional document attachments for the message.
	Attachments []IPCAttachment `json:"attachments,omitempty"`
	// RequestID is an optional correlation ID for matching responses.
	RequestID string `json:"request_id,omitempty"`
}

// IPCEvent is sent from the daemon to the TUI client in response to a message.
type IPCEvent struct {
	Type      string `json:"type"`
	Body      string `json:"body,omitempty"`
	Done      bool   `json:"done,omitempty"`
	RequestID string `json:"request_id,omitempty"`
	// Error message, present when Type is EventTypeError.
	Error string `json:"error,omitempty"`
	// RunID and Seq identify a buffered local-run event for reattach.
	RunID string `json:"run_id,omitempty"`
	Seq   uint64 `json:"seq,omitempty"`
}

// ProjectStatePayload is the JSON payload for EventTypeProjectState.
type ProjectStatePayload struct {
	CWD             string                    `json:"cwd"`
	BindingSource   string                    `json:"binding_source"`
	BindingFrom     string                    `json:"binding_from,omitempty"`
	ActiveAgent     string                    `json:"active_agent"`
	Model           string                    `json:"model"`
	BridgeStatus    string                    `json:"bridge_status"`
	MemoryLayers    []ProjectStateMemoryLayer `json:"memory_layers"`
	CheckpointLayer string                    `json:"checkpoint_layer"`
	LatestRun       *ProjectStateRun          `json:"latest_run,omitempty"`
	// Continuity is optional presentation-only resume evidence. Older daemons
	// omit it and clients must treat absence as unknown, never as confirmed.
	Continuity *ProjectStateContinuity `json:"continuity,omitempty"`

	// Session usage from get-session-stats. Zero/absent when no session file
	// exists or the stats call failed; the panel hides the section then.
	// SessionContextTokens/Window/Pct describe the CURRENT context relative to
	// the model window; the Input/Output/Cost fields are cumulative billing.
	SessionInputTokens   int     `json:"session_input_tokens,omitempty"`
	SessionOutputTokens  int     `json:"session_output_tokens,omitempty"`
	SessionCostUSD       float64 `json:"session_cost_usd,omitempty"`
	SessionContextPct    float64 `json:"session_context_pct,omitempty"`
	SessionContextTokens int     `json:"session_context_tokens,omitempty"`
	SessionContextWindow int     `json:"session_context_window,omitempty"`
	// CompactAfterTokens is deprecated (absolute billing threshold).
	CompactAfterTokens int `json:"compact_after_tokens,omitempty"`
}

// ProjectStateContinuity carries the presentation-only resume state for one
// conversation. PendingHandoffs is a count, not confirmation of acceptance.
type ProjectStateContinuity struct {
	State           string `json:"state"`
	Project         string `json:"project,omitempty"`
	Origin          string `json:"origin,omitempty"`
	PendingHandoffs int    `json:"pending_handoffs,omitempty"`
}

// ProjectStateMemoryLayer describes one memory layer in the project state.
type ProjectStateMemoryLayer struct {
	Name      string `json:"name"`
	Scope     string `json:"scope"`
	Exists    bool   `json:"exists"`
	FileCount int    `json:"file_count"`
}

// ProjectStateRun describes the latest run in the project state.
type ProjectStateRun struct {
	Status     string    `json:"status"`
	Checkpoint string    `json:"checkpoint,omitempty"`
	AgentName  string    `json:"agent_name,omitempty"`
	StartedAt  time.Time `json:"started_at"`
	DurationMs int64     `json:"duration_ms,omitempty"`
}

// RunInfo describes a local run for run_list responses.
type RunInfo struct {
	RunID       string     `json:"run_id"`
	ChatID      int64      `json:"chat_id"`
	State       string     `json:"state"`
	StartedAt   time.Time  `json:"started_at"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	LastSeq     uint64     `json:"last_seq,omitempty"`
	Error       string     `json:"error,omitempty"`
}

// RunStatePayload is the JSON payload for EventTypeRunState.
type RunStatePayload struct {
	RunID       string     `json:"run_id"`
	ChatID      int64      `json:"chat_id"`
	State       string     `json:"state"`
	StartedAt   time.Time  `json:"started_at"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	Error       string     `json:"error,omitempty"`
}

// RunGapPayload is the JSON payload for EventTypeRunGap.
type RunGapPayload struct {
	Dropped uint64 `json:"dropped"`
}

// UploadStartedPayload is the JSON payload for EventTypeUploadStarted.
type UploadStartedPayload struct {
	UploadID  string `json:"upload_id"`
	ChunkSize int    `json:"chunk_size"`
}

// UploadAckPayload is the JSON payload for EventTypeUploadAck.
type UploadAckPayload struct {
	UploadID string `json:"upload_id"`
	Seq      uint32 `json:"seq"`
}

// UploadCompletedPayload is the JSON payload for EventTypeUploadCompleted.
type UploadCompletedPayload struct {
	UploadID string `json:"upload_id"`
	Size     int64  `json:"size"`
}

// GeneratedFile describes a file created or modified during a local run.
type GeneratedFile struct {
	Path    string `json:"path"`
	RelPath string `json:"rel_path,omitempty"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	ModTime string `json:"mod_time,omitempty"`
	RunID   string `json:"run_id,omitempty"`
}

// FileStartPayload is the JSON payload for EventTypeFileStart.
type FileStartPayload struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// FileChunkPayload is the JSON payload for EventTypeFileChunk.
type FileChunkPayload struct {
	Seq  int    `json:"seq"`
	Data string `json:"data"`
}

// FileEndPayload is the JSON payload for EventTypeFileEnd.
type FileEndPayload struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// ProgressPayload is the JSON payload for EventTypeProgress.
// State values mirror pipeline.ProgressState ("working", "waiting",
// "stall_warning", "stall_urgent", "done", "canceled", "failed").
type ProgressPayload struct {
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
	// ToolName carries the active tool for the "working" state.
	ToolName string `json:"tool_name,omitempty"`
	// ToolDone marks the last active tool as finished.
	ToolDone bool `json:"tool_done,omitempty"`
	// ElapsedMs is the run elapsed time at emission.
	ElapsedMs int64 `json:"elapsed_ms,omitempty"`
}
