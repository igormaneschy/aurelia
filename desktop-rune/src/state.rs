//! State types, demo initialization and persisted-state helpers for the Rune client.
//! Extracted from `main.rs` by the rune-state-decomposition change (task 2.1);
//! behavior is unchanged from base 864a76f. `main.rs` keeps entrypoint, wiring and UI.

use std::collections::{HashMap, HashSet};
use std::fs;
use std::path::PathBuf;

use serde::{Deserialize, Serialize};

use aurelia_ipc::ProjectStateContinuity;
use rune::TextEdit;
use rune_kit::shell::{PaneState, TabDragState};
use rune_kit::SelectState;

use crate::bridge::{Bridge, ModelEntry};
use crate::state_reconnect;

pub(crate) const FAKE_ANSWER: &str = r#"## Diagnóstico do hotfix do IPC

O `aurelia-ipc` está serializando o frame **antes** de checar o handshake. Resultado: o daemon responde com erro genérico e o client pinta "desconectado".

Pontos que encontrei:

- O handshake acontece depois do primeiro `write`.
- O timeout de 5 s é menor que o cold start do NAS.
- Falta retry com backoff exponencial.

### Correção sugerida

```rust
async fn handshake(conn: &mut Connection) -> Result<(), IpcError> {
    conn.write(&Hello { version: PROTOCOL }).await?;
    conn.read_timeout(Duration::from_secs(15)).await
}
```

| Etapa | Antes | Depois |
| --- | --- | --- |
| Handshake | depois do write | antes do write |
| Timeout | 5 s | 15 s |
| Retry | nenhum | 3× com backoff |

Quer que eu abra a PR? Veja também a [nota de arquitetura](https://example.com/aurelia/ipc)."#;

#[derive(Clone, Copy, Debug, PartialEq)]
pub(crate) enum Status {
    Idle,
    Busy,
    Unread,
}

pub(crate) struct Session {
    /// Local tab key ("sN" in the demo, "c<chat_id>" live).
    pub(crate) id: String,
    /// Daemon chat id. The demo reserves the desktop namespace (-9001000 - n).
    pub(crate) chat_id: i64,
    pub(crate) title: String,
    pub(crate) subtitle: String,
    /// Relative time under the row title ("há 2 h"); empty in live mode, where the daemon's
    /// `SessionInfo` carries no timestamp.
    pub(crate) detail: String,
    pub(crate) status: Status,
    /// Replies that arrived while another session was selected.
    pub(crate) unread: u32,
}

/// Persisted per-chat unread state and last run each chat has seen.
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct PersistedState {
    #[serde(default)]
    pub(crate) unread: HashMap<i64, u32>,
    #[serde(default)]
    pub(crate) seen_runs: HashMap<i64, String>,
}

/// One notification emitted while the app is running.
#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) struct NotificationRecord {
    pub(crate) chat_id: i64,
    pub(crate) title: String,
    pub(crate) body: String,
}

/// One pending attachment for the next send.
#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) struct Attachment {
    pub(crate) path: PathBuf,
    pub(crate) name: String,
    pub(crate) size: u64,
}

/// One generated file row from the daemon's `file_list` or `file` event.
#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) struct FileRow {
    pub(crate) name: String,
    pub(crate) path: String,
    pub(crate) size: u64,
    pub(crate) mod_time: Option<i64>,
}

/// One cron job rendered from `/cron list`.
#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) struct CronRow {
    pub(crate) id: String,
    pub(crate) title: String,
    pub(crate) schedule: String,
    pub(crate) active: bool,
    pub(crate) next: String,
    pub(crate) approved: bool,
}

/// The /cron review payload (commandresult.CronReview) as the transcript card shows it.
/// Approval itself only happens in the private Telegram chat; the card reports the state and
/// tells the user where to approve.
#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) struct ReviewCard {
    pub(crate) id: String,
    pub(crate) schedule: String,
    pub(crate) prompt: String,
    pub(crate) cwd: String,
    pub(crate) active: bool,
    pub(crate) last_status: String,
    pub(crate) next_run_at: String,
    pub(crate) approved: bool,
}

/// Where the sidebar footer stands with the daemon.
pub(crate) enum Conn {
    /// Fake data, no daemon involved.
    Demo,
    /// `--live`, before the first ping answered.
    Connecting,
    Online { latency_ms: Option<u64>, nas: bool },
    Offline { error: String },
}

/// Real project facts from the daemon's `project_state`.
pub(crate) struct Project {
    pub(crate) cwd: String,
    pub(crate) model: String,
}

/// The assistant turn currently streaming over IPC.
#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) struct LiveRun {
    pub(crate) chat_id: i64,
    /// Index in the chat transcript of the assistant bubble being filled.
    pub(crate) msg: usize,
    /// Index of the user echo owned by this run, when it was started locally.
    pub(crate) user_msg: Option<usize>,
    /// Daemon run id, once any correlated event carried it.
    pub(crate) run_id: String,
    /// Queue/direct item that owns this run, when known.
    pub(crate) item_id: Option<u64>,
    /// Last applied event sequence.
    pub(crate) last_seq: u64,
}

/// Composer text, attachments and history cursor owned by one session.
pub(crate) struct ComposerState {
    pub(crate) draft: TextEdit,
    pub(crate) attachments: Vec<Attachment>,
    pub(crate) hist_index: Option<usize>,
    pub(crate) hist_stash: String,
}

impl ComposerState {
    pub(crate) fn empty() -> Self {
        Self {
            draft: TextEdit::new(""),
            attachments: Vec::new(),
            hist_index: None,
            hist_stash: String::new(),
        }
    }
}

/// One prompt waiting in a session queue.
#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) struct QueueItem {
    pub(crate) id: u64,
    pub(crate) chat_id: i64,
    pub(crate) text: String,
    pub(crate) attachments: Vec<PathBuf>,
}

#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub(crate) struct ChatQueue {
    pub(crate) items: Vec<QueueItem>,
    pub(crate) active: Option<u64>,
    pub(crate) paused: bool,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub(crate) enum ItemKind {
    Send,
    Command,
}

/// The send or command currently owning a session.
#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) struct ActiveItem {
    pub(crate) id: u64,
    pub(crate) kind: ItemKind,
    pub(crate) from_queue: bool,
    pub(crate) run_id: String,
}

pub(crate) struct Msg {
    pub(crate) user: bool,
    pub(crate) text: String,
    /// Set for the /cron review reply: the transcript draws the review card instead of the
    /// raw markdown text, which stays as the fallback when the payload cannot be parsed.
    pub(crate) review: Option<ReviewCard>,
}

pub(crate) struct StreamState {
    pub(crate) chat_id: i64,
    pub(crate) full: String,
    pub(crate) shown: usize,
    /// Index in `messages` of the assistant message being revealed.
    pub(crate) msg: usize,
}

pub(crate) struct State {
    pub(crate) sidebar: PaneState,
    pub(crate) inspector: PaneState,
    pub(crate) sessions: Vec<Session>,
    pub(crate) selected: String,
    pub(crate) renaming: Option<String>,
    pub(crate) rename: TextEdit,
    /// Transcript of the selected session; other sessions live in `by_chat`.
    pub(crate) messages: Vec<Msg>,
    /// Per-chat transcripts, including sessions that are not selected.
    pub(crate) by_chat: HashMap<i64, Vec<Msg>>,
    pub(crate) draft: TextEdit,
    /// Attachments staged for the next send of the selected session.
    pub(crate) attachments: Vec<Attachment>,
    /// Saved composers for sessions that are not selected.
    pub(crate) composers: HashMap<i64, ComposerState>,
    /// Prompt-history browsing over this session's sent messages (↑/↓ in the composer).
    pub(crate) hist_index: Option<usize>,
    pub(crate) hist_stash: String,
    /// Per-session queues and pause state.
    pub(crate) queues: HashMap<i64, ChatQueue>,
    /// Monotonic id for sends, commands and queue items.
    pub(crate) next_item_id: u64,
    /// Send or command owning each session.
    pub(crate) active_items: HashMap<i64, ActiveItem>,
    pub(crate) streaming: Option<StreamState>,
    pub(crate) notice: Option<String>,
    pub(crate) tab_drag: TabDragState,
    pub(crate) next_id: usize,
    /// Present only with `--live`: job queue to the IPC worker.
    pub(crate) live: Option<Bridge>,
    pub(crate) conn: Conn,
    pub(crate) connection_epoch: u64,
    pub(crate) reconnect_pending: bool,
    pub(crate) project: Option<Project>,
    /// Presentation-only resume state per chat; never shared across sessions.
    pub(crate) continuity_by_chat: HashMap<i64, ProjectStateContinuity>,
    /// Generated files per chat, recovered via `file_list` and updated by live `file` events.
    pub(crate) files_by_chat: HashMap<i64, Vec<FileRow>>,
    pub(crate) models: Vec<ModelEntry>,
    pub(crate) model_picker: SelectState,
    /// Demo-only model label ("claude-opus-4.5" until the user picks another).
    pub(crate) demo_model: String,
    pub(crate) cron_jobs: Vec<CronRow>,
    /// Paths with a download in flight, keyed by the daemon path.
    pub(crate) downloading: Vec<String>,
    pub(crate) download_bytes: HashMap<String, u64>,
    /// Assistant turns in flight, one per session.
    pub(crate) live_runs: HashMap<i64, LiveRun>,
    /// Run pill label from progress events, per chat.
    pub(crate) progress_by_chat: HashMap<i64, String>,
    /// Transcript index of the assistant bubble that failed, per chat.
    pub(crate) failed_by_chat: HashMap<i64, usize>,
    /// Text to resend from the "Tentar de novo" button, per chat.
    pub(crate) last_failed_by_chat: HashMap<i64, String>,
    /// Visible history gap size after a reattach, per chat.
    pub(crate) gaps_by_chat: HashMap<i64, u64>,
    /// ⌘K palette: open flag, its query field, and the highlighted row.
    pub(crate) palette_open: bool,
    pub(crate) palette_edit: TextEdit,
    pub(crate) palette_index: usize,
    /// Highlighted row of the slash autocomplete above the composer.
    pub(crate) slash_index: usize,
    /// Draft length when Esc dismissed the slash menu: it stays hidden for that exact text.
    pub(crate) slash_dismissed_for: usize,
    /// A file drag is hovering the transcript/composer column.
    pub(crate) drop_over: bool,
    /// Live chat whose history is in flight; the transcript shows a muted placeholder.
    pub(crate) loading_chat: Option<i64>,
    /// Chat awaiting the "Apagar sessão?" confirmation dialog.
    pub(crate) confirm_delete: Option<i64>,
    /// JSON state file for unread/seen-run persistence (live mode only).
    pub(crate) state_path: Option<PathBuf>,
    /// File written by the macOS notification helper when a notification is clicked.
    pub(crate) focus_request_path: Option<PathBuf>,
    /// Chat id requested by a notification click, waiting for its session to load.
    pub(crate) focus_request: Option<i64>,
    /// Whether terminal notifications may spawn the OS helper (disabled in tests/demo).
    pub(crate) notifications_enabled: bool,
    /// Path to the bundled macOS notification helper, when available.
    pub(crate) notify_helper: Option<PathBuf>,
    /// Persisted unread counts mirrored into Session.unread on every session reload.
    pub(crate) persisted_unread: HashMap<i64, u32>,
    /// Last terminal run id the user has seen for each chat.
    pub(crate) seen_runs: HashMap<i64, String>,
    /// Latest terminal run id reported for each chat.
    pub(crate) latest_terminal_runs: HashMap<i64, String>,
    /// Terminal notifications already emitted (deduplicates replayed events).
    pub(crate) notified_terminals: HashSet<String>,
    /// In-memory trace of notifications (testable; also useful for diagnostics).
    pub(crate) notification_log: Vec<NotificationRecord>,
    /// Timestamp of the latest user message per chat; file cards older than this
    /// turn stay only in the inspector instead of sticking under new replies.
    pub(crate) last_user_message_at: HashMap<i64, Option<i64>>,
}

pub(crate) fn init() -> State {
    let (sessions, files_by_chat) = state_reconnect::demo_state_fixtures();
    State {
        sidebar: PaneState::new(276.0).range(136.0, 640.0),
        inspector: PaneState::new(300.0).range(240.0, 460.0).collapsed(),
        selected: sessions[0].id.clone(),
        sessions,
        renaming: None,
        rename: TextEdit::new(""),
        messages: demo_seed_messages(),
        by_chat: HashMap::new(),
        draft: TextEdit::new(""),
        attachments: Vec::new(),
        composers: HashMap::new(),
        hist_index: None,
        hist_stash: String::new(),
        queues: HashMap::new(),
        next_item_id: 1,
        active_items: HashMap::new(),
        streaming: None,
        notice: None,
        tab_drag: TabDragState::new(),
        next_id: 4,
        live: None,
        conn: Conn::Demo,
        connection_epoch: 0,
        reconnect_pending: false,
        project: None,
        continuity_by_chat: HashMap::new(),
        files_by_chat,
        models: demo_seed_models(),
        model_picker: SelectState::new(),
        demo_model: "claude-opus-4.5".into(),
        cron_jobs: Vec::new(),
        downloading: Vec::new(),
        download_bytes: HashMap::new(),
        live_runs: HashMap::new(),
        progress_by_chat: HashMap::new(),
        failed_by_chat: HashMap::new(),
        last_failed_by_chat: HashMap::new(),
        gaps_by_chat: HashMap::new(),
        palette_open: false,
        palette_edit: TextEdit::new(""),
        palette_index: 0,
        slash_index: 0,
        slash_dismissed_for: 0,
        drop_over: false,
        loading_chat: None,
        confirm_delete: None,
        state_path: None,
        focus_request_path: None,
        focus_request: None,
        notifications_enabled: false,
        notify_helper: None,
        persisted_unread: HashMap::new(),
        seen_runs: HashMap::new(),
        latest_terminal_runs: HashMap::new(),
        notified_terminals: HashSet::new(),
        notification_log: Vec::new(),
        last_user_message_at: HashMap::new(),
    }
}

/// Demo seed transcript shown before any daemon connection.
fn demo_seed_messages() -> Vec<Msg> {
    vec![
        Msg { user: true, text: "Revisa o hotfix do IPC e me diz o que falta para fechar.".into(), review: None },
        Msg { user: false, text: FAKE_ANSWER.to_owned(), review: None },
    ]
}

/// Demo model catalogue offered before the daemon reports the real one.
fn demo_seed_models() -> Vec<ModelEntry> {
    vec![
        ModelEntry { provider: "anthropic".into(), id: "claude-opus-4.5".into() },
        ModelEntry { provider: "openai".into(), id: "gpt-5.2".into() },
    ]
}

impl State {
    pub(crate) fn load_persisted_state(&mut self) {
        let Some(path) = self.state_path.as_ref() else { return };
        let Ok(content) = fs::read_to_string(path) else { return };
        let Ok(saved) = serde_json::from_str::<PersistedState>(&content) else { return };
        self.persisted_unread = saved.unread;
        self.seen_runs = saved.seen_runs;
    }

    pub(crate) fn persist_state(&self) {
        let Some(path) = self.state_path.as_ref() else { return };
        let saved = PersistedState {
            unread: self.persisted_unread.clone(),
            seen_runs: self.seen_runs.clone(),
        };
        let Ok(encoded) = serde_json::to_string_pretty(&saved) else { return };
        if let Some(parent) = path.parent()
            && let Err(error) = fs::create_dir_all(parent)
        {
            eprintln!("[aurelia-rune] state dir: {error}");
            return;
        }
        if let Err(error) = fs::write(path, encoded) {
            eprintln!("[aurelia-rune] persist state: {error}");
        }
    }
}
