use serde::{Deserialize, Serialize};

/// Default TUI local DM chat id. The desktop client shares this namespace so a
/// conversation started in the TUI can continue here.
pub const RESERVED_TUI_CHAT_ID: i64 = -9_000_001;

/// Lowest reserved TUI local chat id.
pub const RESERVED_TUI_CHAT_ID_FLOOR: i64 = -9_000_009;

/// Returns true when `chat_id` belongs to the reserved local TUI namespace.
pub fn is_reserved_tui_id(chat_id: i64) -> bool {
    (RESERVED_TUI_CHAT_ID_FLOOR..=RESERVED_TUI_CHAT_ID).contains(&chat_id)
}

// Client -> daemon message types.
pub const MSG_SEND: &str = "send";
pub const MSG_COMMAND: &str = "command";
pub const MSG_HISTORY: &str = "history";
pub const MSG_SESSIONS: &str = "sessions";
pub const MSG_SESSION_CREATE: &str = "session_create";
pub const MSG_SESSION_OPEN: &str = "session_open";
pub const MSG_SESSION_DELETE: &str = "session_delete";
pub const MSG_SESSION_RENAME: &str = "session_rename";
pub const MSG_PROJECT_STATE: &str = "project_state";
pub const MSG_MODELS: &str = "models";
pub const MSG_RUN_LIST: &str = "run_list";
pub const MSG_RUN_ATTACH: &str = "run_attach";
pub const MSG_RUN_CANCEL: &str = "run_cancel";
pub const MSG_FILE_DOWNLOAD: &str = "file_download";
pub const MSG_FILE_LIST: &str = "file_list";

// Daemon -> client event types.
pub const EVENT_ACK: &str = "ack";
pub const EVENT_MESSAGE: &str = "message";
pub const EVENT_STREAM_CHUNK: &str = "stream_chunk";
pub const EVENT_STREAM_END: &str = "stream_end";
pub const EVENT_ERROR: &str = "error";
pub const EVENT_HISTORY: &str = "history";
pub const EVENT_SESSIONS: &str = "sessions";
pub const EVENT_SESSION_CREATED: &str = "session_created";
pub const EVENT_SESSION_OPENED: &str = "session_opened";
pub const EVENT_SESSION_DELETED: &str = "session_deleted";
pub const EVENT_SESSION_RENAMED: &str = "session_renamed";
pub const EVENT_PROJECT_STATE: &str = "project_state";
pub const EVENT_MODELS: &str = "models";
pub const EVENT_PROGRESS: &str = "progress";
pub const EVENT_RUN_STATE: &str = "run_state";
pub const EVENT_RUN_LIST: &str = "run_list";
pub const EVENT_RUN_GAP: &str = "run_gap";
pub const EVENT_COMMAND_RESULT: &str = "command_result";
pub const EVENT_UPLOAD_STARTED: &str = "upload_started";
pub const EVENT_UPLOAD_ACK: &str = "upload_ack";
pub const EVENT_UPLOAD_COMPLETED: &str = "upload_completed";
pub const EVENT_UPLOAD_ABORTED: &str = "upload_aborted";
pub const EVENT_FILE: &str = "file";
pub const EVENT_FILE_START: &str = "file_start";
pub const EVENT_FILE_CHUNK: &str = "file_chunk";
pub const EVENT_FILE_END: &str = "file_end";
pub const EVENT_FILE_LIST: &str = "file_list";

/// Maximum document attachment size accepted by the daemon (25 MB).
pub const MAX_ATTACHMENT_BYTES: usize = 25 * 1024 * 1024;

/// Raw chunk size used by the chunked upload client (32 KiB).
pub const UPLOAD_CHUNK_BYTES: usize = 32 * 1024;

/// Optional protocol features declared by the desktop client.
pub const CLIENT_CAPABILITIES: &[&str] = &["background_runs", "run_reattach", "chunked_uploads", "structured_commands"];

/// Image attachment sent to the daemon. Local IPC uses `path`; `data` is the
/// base64 fallback accepted by the daemon but not used by this client.
#[derive(Debug, Clone, Default, Serialize, Deserialize)]
pub struct IpcImage {
    #[serde(skip_serializing_if = "Option::is_none")]
    pub upload_id: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub path: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub data: Option<String>,
    pub media_type: String,
}

/// Document attachment sent to the daemon. The daemon copies the file into the
/// active project's `uploads/` directory, so `path` must be absolute.
#[derive(Debug, Clone, Default, Serialize, Deserialize)]
pub struct IpcAttachment {
    #[serde(skip_serializing_if = "Option::is_none")]
    pub upload_id: Option<String>,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub path: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub name: Option<String>,
}

/// Request sent from the desktop client to the daemon.
#[derive(Debug, Clone, Default, Serialize)]
pub struct IpcMessage {
    #[serde(rename = "type")]
    pub msg_type: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub chat_id: Option<i64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub thread_id: Option<i64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub user_id: Option<i64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub text: Option<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub images: Vec<IpcImage>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub attachments: Vec<IpcAttachment>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub request_id: Option<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub capabilities: Vec<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub run_id: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub after_seq: Option<u64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub upload_id: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub seq: Option<u32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub name: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub media_type: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub kind: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub size: Option<i64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub data: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub path: Option<String>,
}

impl IpcMessage {
    fn new(msg_type: &str, request_id: String) -> Self {
        Self {
            msg_type: msg_type.to_owned(),
            request_id: Some(request_id),
            ..Self::default()
        }
    }

    pub fn send(
        chat_id: i64,
        user_id: i64,
        text: impl Into<String>,
        images: Vec<IpcImage>,
        attachments: Vec<IpcAttachment>,
        request_id: impl Into<String>,
    ) -> Self {
        Self {
            chat_id: Some(chat_id),
            user_id: Some(user_id),
            text: Some(text.into()),
            images,
            attachments,
            capabilities: CLIENT_CAPABILITIES.iter().map(|cap| (*cap).to_owned()).collect(),
            ..Self::new(MSG_SEND, request_id.into())
        }
    }

    pub fn command(
        chat_id: i64,
        user_id: i64,
        text: impl Into<String>,
        request_id: impl Into<String>,
    ) -> Self {
        Self {
            chat_id: Some(chat_id),
            user_id: Some(user_id),
            text: Some(text.into()),
            capabilities: CLIENT_CAPABILITIES.iter().map(|cap| (*cap).to_owned()).collect(),
            ..Self::new(MSG_COMMAND, request_id.into())
        }
    }

    pub fn history(chat_id: i64, user_id: i64, request_id: impl Into<String>) -> Self {
        Self {
            chat_id: Some(chat_id),
            user_id: Some(user_id),
            ..Self::new(MSG_HISTORY, request_id.into())
        }
    }

    pub fn sessions(request_id: impl Into<String>) -> Self {
        Self::new(MSG_SESSIONS, request_id.into())
    }

    pub fn session_create(name: impl Into<String>, request_id: impl Into<String>) -> Self {
        Self {
            text: Some(name.into()),
            ..Self::new(MSG_SESSION_CREATE, request_id.into())
        }
    }

    pub fn session_open(chat_id: i64, request_id: impl Into<String>) -> Self {
        Self {
            chat_id: Some(chat_id),
            ..Self::new(MSG_SESSION_OPEN, request_id.into())
        }
    }

    pub fn session_delete(chat_id: i64, request_id: impl Into<String>) -> Self {
        Self {
            chat_id: Some(chat_id),
            ..Self::new(MSG_SESSION_DELETE, request_id.into())
        }
    }

    pub fn session_rename(
        chat_id: i64,
        name: impl Into<String>,
        request_id: impl Into<String>,
    ) -> Self {
        Self {
            chat_id: Some(chat_id),
            text: Some(name.into()),
            ..Self::new(MSG_SESSION_RENAME, request_id.into())
        }
    }

    pub fn project_state(chat_id: i64, user_id: i64, request_id: impl Into<String>) -> Self {
        Self {
            chat_id: Some(chat_id),
            user_id: Some(user_id),
            ..Self::new(MSG_PROJECT_STATE, request_id.into())
        }
    }

    pub fn models(user_id: i64, request_id: impl Into<String>) -> Self {
        Self {
            user_id: Some(user_id),
            ..Self::new(MSG_MODELS, request_id.into())
        }
    }

    pub fn run_list(chat_id: i64, user_id: i64, request_id: impl Into<String>) -> Self {
        Self {
            chat_id: Some(chat_id),
            user_id: Some(user_id),
            ..Self::new(MSG_RUN_LIST, request_id.into())
        }
    }

    pub fn run_attach(
        chat_id: i64,
        user_id: i64,
        run_id: impl Into<String>,
        after_seq: u64,
        request_id: impl Into<String>,
    ) -> Self {
        Self {
            chat_id: Some(chat_id),
            user_id: Some(user_id),
            run_id: Some(run_id.into()),
            after_seq: Some(after_seq),
            capabilities: CLIENT_CAPABILITIES.iter().map(|cap| (*cap).to_owned()).collect(),
            ..Self::new(MSG_RUN_ATTACH, request_id.into())
        }
    }

    pub fn run_cancel(
        chat_id: i64,
        user_id: i64,
        run_id: Option<String>,
        request_id: impl Into<String>,
    ) -> Self {
        Self {
            chat_id: Some(chat_id),
            user_id: Some(user_id),
            run_id,
            ..Self::new(MSG_RUN_CANCEL, request_id.into())
        }
    }

    pub fn upload_begin(
        name: impl Into<String>,
        kind: impl Into<String>,
        media_type: impl Into<String>,
        size: i64,
        request_id: impl Into<String>,
    ) -> Self {
        Self {
            name: Some(name.into()),
            kind: Some(kind.into()),
            media_type: Some(media_type.into()),
            size: Some(size),
            capabilities: CLIENT_CAPABILITIES.iter().map(|cap| (*cap).to_owned()).collect(),
            ..Self::new("upload_begin", request_id.into())
        }
    }

    pub fn upload_chunk(
        upload_id: impl Into<String>,
        seq: u32,
        data: impl Into<String>,
        request_id: impl Into<String>,
    ) -> Self {
        Self {
            upload_id: Some(upload_id.into()),
            seq: Some(seq),
            data: Some(data.into()),
            ..Self::new("upload_chunk", request_id.into())
        }
    }

    pub fn upload_end(upload_id: impl Into<String>, request_id: impl Into<String>) -> Self {
        Self {
            upload_id: Some(upload_id.into()),
            ..Self::new("upload_end", request_id.into())
        }
    }

    pub fn upload_abort(upload_id: impl Into<String>, request_id: impl Into<String>) -> Self {
        Self {
            upload_id: Some(upload_id.into()),
            ..Self::new("upload_abort", request_id.into())
        }
    }

    pub fn file_download(
        chat_id: i64,
        user_id: i64,
        path: impl Into<String>,
        request_id: impl Into<String>,
    ) -> Self {
        Self {
            chat_id: Some(chat_id),
            user_id: Some(user_id),
            path: Some(path.into()),
            ..Self::new(MSG_FILE_DOWNLOAD, request_id.into())
        }
    }

    pub fn file_list(
        chat_id: i64,
        user_id: i64,
        request_id: impl Into<String>,
    ) -> Self {
        Self {
            chat_id: Some(chat_id),
            user_id: Some(user_id),
            ..Self::new(MSG_FILE_LIST, request_id.into())
        }
    }
}

/// Event sent from the daemon to the desktop client.
#[derive(Debug, Clone, Default, Deserialize, Serialize)]
pub struct IpcEvent {
    #[serde(rename = "type")]
    pub msg_type: String,
    #[serde(default)]
    pub body: String,
    #[serde(default)]
    pub done: bool,
    #[serde(default)]
    pub request_id: String,
    #[serde(default)]
    pub error: String,
    #[serde(default)]
    pub run_id: String,
    #[serde(default)]
    pub seq: u64,
}

/// One local run returned by the `run_list` event.
#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct RunInfo {
    pub run_id: String,
    pub chat_id: i64,
    pub state: String,
    pub started_at: String,
    pub completed_at: Option<String>,
    pub last_seq: u64,
    pub error: String,
}

/// JSON payload of a `run_state` event.
#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct RunStatePayload {
    pub run_id: String,
    pub chat_id: i64,
    pub state: String,
    pub started_at: String,
    pub completed_at: Option<String>,
    pub error: String,
}

/// JSON payload of a `run_gap` event.
#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct RunGapPayload {
    pub dropped: u64,
}

/// JSON payload of an `upload_started` event.
#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct UploadStartedPayload {
    pub upload_id: String,
    pub chunk_size: i64,
}

/// One generated file announced by a `file` event.
#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct GeneratedFile {
    pub path: String,
    pub rel_path: String,
    pub name: String,
    pub size: i64,
    pub mod_time: String,
    pub run_id: String,
}

/// JSON payload of a `file_start` event.
#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct FileStartPayload {
    pub path: String,
    pub name: String,
    pub size: i64,
}

/// JSON payload of a `file_chunk` event.
#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct FileChunkPayload {
    pub seq: i64,
    pub data: String,
}

/// JSON payload of a `file_end` event.
#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct FileEndPayload {
    pub path: String,
    pub size: i64,
}

/// JSON payload of a `project_state` event.
#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct ProjectStatePayload {
    pub cwd: String,
    pub binding_source: String,
    pub binding_from: String,
    pub active_agent: String,
    pub model: String,
    pub bridge_status: String,
    pub memory_layers: Vec<ProjectStateMemoryLayer>,
    pub checkpoint_layer: String,
    pub latest_run: Option<ProjectStateRun>,
    /// Presentation-only resume evidence; absent from older daemons.
    pub continuity: Option<ProjectStateContinuity>,
    pub session_input_tokens: i64,
    pub session_output_tokens: i64,
    pub session_cost_usd: f64,
    pub session_context_pct: f64,
    pub session_context_tokens: i64,
    pub session_context_window: i64,
}

/// Presentation-only resume state for one conversation. `pending_handoffs`
/// is a count and never proof that a handoff was accepted.
#[derive(Debug, Clone, Default, PartialEq, Eq, Deserialize, Serialize)]
#[serde(default)]
pub struct ProjectStateContinuity {
    pub state: String,
    pub project: String,
    pub origin: String,
    pub pending_handoffs: i64,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct ProjectStateMemoryLayer {
    pub name: String,
    pub scope: String,
    pub exists: bool,
    pub file_count: i64,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct ProjectStateRun {
    pub status: String,
    pub checkpoint: String,
    pub agent_name: String,
    pub started_at: String,
    pub duration_ms: i64,
}

/// JSON payload of a `progress` event.
#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct ProgressPayload {
    pub state: String,
    pub detail: String,
    pub tool_name: String,
    pub tool_done: bool,
    pub elapsed_ms: i64,
}

/// One provider/model entry returned by the `models` event.
#[derive(Debug, Clone, Default, Deserialize, Serialize)]
pub struct TuiModelEntry {
    pub provider: String,
    pub id: String,
}

/// One local session returned by the `sessions` event.
#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct SessionInfo {
    pub chat_id: i64,
    pub name: String,
    pub message_count: i64,
}

/// One user/assistant message returned by the `history` event.
#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct HistoryMessage {
    pub sender: String,
    pub text: String,
    pub timestamp: String,
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn send_message_uses_wire_field_names() {
        let message = IpcMessage::send(
            RESERVED_TUI_CHAT_ID,
            501,
            "olá",
            vec![IpcImage {
                upload_id: None,
                path: Some("/tmp/a.png".into()),
                data: None,
                media_type: "image/png".into(),
            }],
            vec![],
            "req-1",
        );

        let json = serde_json::to_value(&message).unwrap();
        assert_eq!(json["type"], MSG_SEND);
        assert_eq!(json["chat_id"], RESERVED_TUI_CHAT_ID);
        assert_eq!(json["user_id"], 501);
        assert_eq!(json["images"][0]["media_type"], "image/png");
        assert!(json.get("attachments").is_none());
    }

    #[test]
    fn file_list_uses_wire_fields() {
        let message = IpcMessage::file_list(RESERVED_TUI_CHAT_ID, 501, "req-files");
        assert_eq!(message.msg_type, MSG_FILE_LIST);
        assert_eq!(message.chat_id, Some(RESERVED_TUI_CHAT_ID));
    }

    #[test]
    fn file_download_uses_wire_fields() {
        let message = IpcMessage::file_download(RESERVED_TUI_CHAT_ID, 501, "/tmp/report.md", "req-file");
        assert_eq!(message.msg_type, MSG_FILE_DOWNLOAD);
        assert_eq!(message.path.as_deref(), Some("/tmp/report.md"));
    }

    #[test]
    fn send_declares_required_capabilities() {
        let message = IpcMessage::send(RESERVED_TUI_CHAT_ID, 501, "olá", vec![], vec![], "req-1");
        assert!(message.capabilities.contains(&"background_runs".to_owned()));
        assert!(message.capabilities.contains(&"run_reattach".to_owned()));
    }

    #[test]
    fn run_messages_use_wire_fields() {
        let list = IpcMessage::run_list(RESERVED_TUI_CHAT_ID, 501, "req-list");
        assert_eq!(list.msg_type, MSG_RUN_LIST);
        assert_eq!(list.chat_id, Some(RESERVED_TUI_CHAT_ID));

        let attach = IpcMessage::run_attach(RESERVED_TUI_CHAT_ID, 501, "run-1", 7, "req-attach");
        assert_eq!(attach.msg_type, MSG_RUN_ATTACH);
        assert_eq!(attach.run_id.as_deref(), Some("run-1"));
        assert_eq!(attach.after_seq, Some(7));

        let cancel = IpcMessage::run_cancel(RESERVED_TUI_CHAT_ID, 501, None, "req-cancel");
        assert_eq!(cancel.msg_type, MSG_RUN_CANCEL);
        assert!(cancel.run_id.is_none());
    }

    #[test]
    fn project_state_continuity_is_optional_and_scoped_metadata() {
        let old: ProjectStatePayload = serde_json::from_value(serde_json::json!({"cwd": "/repo"})).unwrap();
        assert!(old.continuity.is_none());
        let current: ProjectStatePayload = serde_json::from_value(serde_json::json!({
            "cwd": "/repo",
            "continuity": {"state": "confirmed", "project": "personal/aurelia", "origin": "pi", "pending_handoffs": 0}
        }))
        .unwrap();
        let continuity = current.continuity.expect("continuity payload");
        assert_eq!(continuity.state, "confirmed");
        assert_eq!(continuity.project, "personal/aurelia");
        assert_eq!(continuity.origin, "pi");
        assert_eq!(continuity.pending_handoffs, 0);
    }

    #[test]
    fn reserved_namespace_matches_daemon_range() {
        assert!(is_reserved_tui_id(RESERVED_TUI_CHAT_ID));
        assert!(is_reserved_tui_id(RESERVED_TUI_CHAT_ID_FLOOR));
        assert!(!is_reserved_tui_id(RESERVED_TUI_CHAT_ID_FLOOR - 1));
        assert!(!is_reserved_tui_id(0));
    }
}
