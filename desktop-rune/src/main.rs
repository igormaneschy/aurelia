#![forbid(unsafe_code)]

//! Aurelia desktop client, P1: real IPC with the daemon over `aurelia-ipc`.
//!
//! Without arguments the app runs entirely on fake demo data (P0 behaviour: scenes and tests
//! intact). `--live` boots the IPC worker and replaces sessions, history, streaming, project
//! and generated files with real daemon data. `--probe` performs one scripted round-trip
//! without the UI (see `probe.rs`).
//!
//! `cargo run` opens the demo window; `cargo run -- --live` the real one.
//! `cargo run -- --snap shot.png --scene session` renders headless
//! (also `--scene streaming`, `--scene inspector`, `--theme light`).

mod bridge;
mod probe;

use std::collections::HashMap;
use std::path::{Path, PathBuf};

use bridge::{Bridge, Job, ModelEntry, SessionRow, UiEvent};
use rune::{
    App, AppSpec, Chrome, Cx, El, FileDialogOptions, Icon, Key, KeyEvent, ScrollSpec, Spring, TextEdit, Tx,
    col, el, row, text,
};
use rune_kit::shell::{
    self, PaneMotion, PaneState, RowStatus, Sidebar, SidebarPeek, SidebarRow, SidebarSection, SidebarToggle,
    SplitView, TabDragState, TabItem, TabItemStatus, TabOrientation, TabReorder, TabStrip, Toolbar,
};
use rune_kit::{
    Button, ButtonVariant, ControlSize, Dialog, IconButton, IconButtonVariant, Kit, Markdown,
    Select, SelectState, TextArea, TextInput, root,
};

static PLUS: Icon = Icon {
    name: "aurelia-plus",
    view: 16.0,
    body: r#"<path d="M8 3.5V12.5M3.5 8H12.5" stroke="currentColor" stroke-width="1.2" stroke-linecap="round"/>"#,
};
static SEARCH: Icon = Icon {
    name: "aurelia-search",
    view: 16.0,
    body: r#"<circle cx="7" cy="7" r="3.75" stroke="currentColor" stroke-width="1.2" fill="none"/><path d="M10 10L12.75 12.75" stroke="currentColor" stroke-width="1.2" stroke-linecap="round"/>"#,
};
static SLIDERS: Icon = Icon {
    name: "aurelia-sliders",
    view: 16.0,
    body: r#"<path d="M3 5H13M3 11H13" stroke="currentColor" stroke-width="1.2" stroke-linecap="round"/><circle cx="6" cy="5" r="1.6" fill="currentColor"/><circle cx="10.5" cy="11" r="1.6" fill="currentColor"/>"#,
};

const ROW: f32 = 45.0;
const GAP: f32 = 4.0;
/// The transcript column stops growing here, like OpenCode's reading column.
const COLUMN: f32 = 780.0;
/// Attachment limits mirrored from the daemon's IPC contract.
const MAX_ATTACHMENTS: usize = 10;
const MAX_ATTACHMENT_BYTES: u64 = 25 * 1024 * 1024;
/// Slash commands offered by the composer menu and the ⌘K palette, with their PT hints.
const SLASH: &[(&str, &str)] = &[
    ("/help", "Ajuda do daemon"),
    ("/status", "Status do agente"),
    ("/usage", "Uso de tokens"),
    ("/model", "Trocar modelo"),
    ("/cwd", "Diretório de trabalho"),
    ("/mode", "Modo do agente"),
    ("/agents", "Perfis de agente"),
    ("/reset", "Reiniciar o contexto"),
    ("/new", "Nova sessão"),
    ("/cron list", "Listar crons"),
    ("/stop", "Parar o turno"),
];

const FAKE_ANSWER: &str = r#"## Diagnóstico do hotfix do IPC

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
enum Status {
    Idle,
    Busy,
    Unread,
}

struct Session {
    /// Local tab key ("sN" in the demo, "c<chat_id>" live).
    id: String,
    /// Daemon chat id. The demo reserves the desktop namespace (-9001000 - n).
    chat_id: i64,
    title: String,
    subtitle: String,
    /// Relative time under the row title ("há 2 h"); empty in live mode, where the daemon's
    /// `SessionInfo` carries no timestamp.
    detail: String,
    status: Status,
    /// Replies that arrived while another session was selected.
    unread: u32,
}

/// One pending attachment for the next send.
#[derive(Clone, Debug, PartialEq, Eq)]
struct Attachment {
    path: PathBuf,
    name: String,
    size: u64,
}

/// One generated file row from the daemon's `file_list` or `file` event.
#[derive(Clone, Debug, PartialEq, Eq)]
struct FileRow {
    name: String,
    path: String,
    size: u64,
}

/// One cron job rendered from `/cron list`.
#[derive(Clone, Debug, PartialEq, Eq)]
struct CronRow {
    id: String,
    title: String,
    schedule: String,
    active: bool,
    next: String,
    approved: bool,
}

/// The /cron review payload (commandresult.CronReview) as the transcript card shows it.
/// Approval itself only happens in the private Telegram chat; the card reports the state and
/// tells the user where to approve.
#[derive(Clone, Debug, PartialEq, Eq)]
struct ReviewCard {
    id: String,
    schedule: String,
    prompt: String,
    cwd: String,
    active: bool,
    last_status: String,
    next_run_at: String,
    approved: bool,
}

/// Where the sidebar footer stands with the daemon.
enum Conn {
    /// Fake data, no daemon involved.
    Demo,
    /// `--live`, before the first ping answered.
    Connecting,
    Online { latency_ms: Option<u64>, nas: bool },
    Offline { error: String },
}

/// Real project facts from the daemon's `project_state`.
struct Project {
    cwd: String,
    model: String,
}

/// The assistant turn currently streaming over IPC.
struct LiveRun {
    chat_id: i64,
    /// Index in `messages` of the assistant bubble being filled.
    msg: usize,
}

struct Msg {
    user: bool,
    text: String,
    /// Set for the /cron review reply: the transcript draws the review card instead of the
    /// raw markdown text, which stays as the fallback when the payload cannot be parsed.
    review: Option<ReviewCard>,
}

struct StreamState {
    full: String,
    shown: usize,
    /// Index in `messages` of the assistant message being revealed.
    msg: usize,
}

/// One row of the ⌘K palette.
#[derive(Clone, Debug, PartialEq, Eq)]
enum PaletteItem {
    Session(i64),
    Command(&'static str),
    Action(&'static str),
}

/// Keyboard navigation with clamp at both ends, shared by the palette and the slash menu.
fn step_index(current: usize, len: usize, delta: isize) -> usize {
    if len == 0 {
        return 0;
    }
    let cur = current.min(len - 1) as isize;
    (cur + delta).clamp(0, len as isize - 1) as usize
}

struct State {
    sidebar: PaneState,
    inspector: PaneState,
    sessions: Vec<Session>,
    selected: String,
    renaming: Option<String>,
    rename: TextEdit,
    /// Transcript of the selected session; other sessions live in `by_chat`.
    messages: Vec<Msg>,
    /// Per-chat transcripts, including sessions that are not selected.
    by_chat: HashMap<i64, Vec<Msg>>,
    draft: TextEdit,
    /// Attachments staged for the next send.
    attachments: Vec<Attachment>,
    /// Pending prompts while a run is in flight: originating chat id plus text.
    queue: Vec<(i64, String)>,
    /// Prompt-history browsing over this session's sent messages (↑/↓ in the composer).
    hist_index: Option<usize>,
    hist_stash: String,
    streaming: Option<StreamState>,
    notice: Option<String>,
    tab_drag: TabDragState,
    next_id: usize,
    /// Present only with `--live`: job queue to the IPC worker.
    live: Option<Bridge>,
    conn: Conn,
    project: Option<Project>,
    /// Generated files per chat, recovered via `file_list` and updated by live `file` events.
    files_by_chat: HashMap<i64, Vec<FileRow>>,
    models: Vec<ModelEntry>,
    model_picker: SelectState,
    /// Demo-only model label ("claude-opus-4.5" until the user picks another).
    demo_model: String,
    cron_jobs: Vec<CronRow>,
    /// Paths with a download in flight, keyed by the daemon path.
    downloading: Vec<String>,
    download_bytes: HashMap<String, u64>,
    /// The live assistant turn in flight, if any.
    live_run: Option<LiveRun>,
    /// Run pill label from progress events.
    progress: Option<String>,
    /// `messages` index of the assistant bubble that failed.
    failed_at: Option<usize>,
    /// Text to resend from the "Tentar de novo" button.
    last_failed: Option<String>,
    /// ⌘K palette: open flag, its query field, and the highlighted row.
    palette_open: bool,
    palette_edit: TextEdit,
    palette_index: usize,
    /// Highlighted row of the slash autocomplete above the composer.
    slash_index: usize,
    /// Draft length when Esc dismissed the slash menu: it stays hidden for that exact text.
    slash_dismissed_for: usize,
    /// A file drag is hovering the transcript/composer column.
    drop_over: bool,
    /// Live chat whose history is in flight; the transcript shows a muted placeholder.
    loading_chat: Option<i64>,
    /// Chat awaiting the "Apagar sessão?" confirmation dialog.
    confirm_delete: Option<i64>,
}

fn init() -> State {
    let s = |id: &str, chat_id: i64, title: &str, subtitle: &str, detail: &str, status| Session {
        id: id.into(),
        chat_id,
        title: title.into(),
        subtitle: subtitle.into(),
        detail: detail.into(),
        status,
        unread: 0,
    };
    let sessions = vec![
        s("s1", -9_001_000, "DM principal", "~/aurelia", "agora", Status::Unread),
        s("s2", -9_001_001, "aurelia — hotfix ipc", "aurelia/ipc", "há 2 h", Status::Busy),
        s("s3", -9_001_002, "revisão do backlog", "aurelia", "ontem", Status::Idle),
        s("s4", -9_001_003, "ideias desktop", "~/ideias", "há 3 d", Status::Unread),
    ];
    let files_by_chat = HashMap::from([(
        sessions[0].chat_id,
        vec![
            FileRow { name: "patch-ipc.diff".into(), path: "patch-ipc.diff".into(), size: 1024 },
            FileRow { name: "relatorio-hotfix.md".into(), path: "relatorio-hotfix.md".into(), size: 2048 },
        ],
    )]);
    State {
        sidebar: PaneState::new(276.0).range(136.0, 640.0),
        inspector: PaneState::new(300.0).range(240.0, 460.0).collapsed(),
        selected: sessions[0].id.clone(),
        sessions,
        renaming: None,
        rename: TextEdit::new(""),
        messages: vec![
            Msg { user: true, text: "Revisa o hotfix do IPC e me diz o que falta para fechar.".into(), review: None },
            Msg { user: false, text: FAKE_ANSWER.to_owned(), review: None },
        ],
        by_chat: HashMap::new(),
        draft: TextEdit::new(""),
        attachments: Vec::new(),
        queue: Vec::new(),
        streaming: None,
        notice: None,
        tab_drag: TabDragState::new(),
        next_id: 4,
        live: None,
        conn: Conn::Demo,
        project: None,
        files_by_chat,
        models: vec![
            ModelEntry { provider: "anthropic".into(), id: "claude-opus-4.5".into() },
            ModelEntry { provider: "openai".into(), id: "gpt-5.2".into() },
        ],
        model_picker: SelectState::new(),
        demo_model: "claude-opus-4.5".into(),
        cron_jobs: Vec::new(),
        downloading: Vec::new(),
        download_bytes: HashMap::new(),
        hist_index: None,
        hist_stash: String::new(),
        live_run: None,
        progress: None,
        failed_at: None,
        last_failed: None,
        palette_open: false,
        palette_edit: TextEdit::new(""),
        palette_index: 0,
        slash_index: 0,
        slash_dismissed_for: 0,
        drop_over: false,
        loading_chat: None,
        confirm_delete: None,
    }
}

impl State {
    fn dispatch(&self, job: Job) {
        if let Some(bridge) = &self.live {
            let chat_id = match &job {
                Job::Open { chat_id }
                | Job::Send { chat_id, .. }
                | Job::Cancel { chat_id }
                | Job::DeleteSession { chat_id }
                | Job::RenameSession { chat_id, .. }
                | Job::Command { chat_id, .. }
                | Job::ProjectState { chat_id }
                | Job::FileList { chat_id }
                | Job::Download { chat_id, .. } => Some(*chat_id),
                Job::Boot | Job::CreateSession { .. } | Job::Models => None,
            };
            // Demo sentinel ids (-9001000-n) must never reach the daemon.
            if chat_id.is_some_and(|id| id < -9_000_009) {
                eprintln!("[aurelia-rune] job com chat_id demo descartado: {chat_id:?}");
                return;
            }
            bridge.send(job);
        }
    }

    fn selected_chat(&self) -> Option<i64> {
        self.sessions
            .iter()
            .find(|session| session.id == self.selected)
            .map(|session| session.chat_id)
    }

    /// Generated files that belong to the selected chat; other chats never see them.
    fn selected_files(&self) -> &[FileRow] {
        self.selected_chat()
            .and_then(|chat_id| self.files_by_chat.get(&chat_id))
            .map(Vec::as_slice)
            .unwrap_or(&[])
    }

    fn is_streaming(&self) -> bool {
        self.streaming.is_some() || self.live_run.is_some()
    }

    /// Parks the current transcript and restores the target session's, without IPC.
    fn switch_to(&mut self, id: &str) {
        if self.selected == id {
            return;
        }
        let previous = self.selected_chat();
        let current = std::mem::take(&mut self.messages);
        if let Some(chat) = previous {
            self.by_chat.insert(chat, current);
        }
        self.selected = id.to_owned();
        self.messages = self
            .selected_chat()
            .and_then(|chat| self.by_chat.remove(&chat))
            .unwrap_or_default();
        self.progress = None;
        self.failed_at = None;
        self.last_failed = None;
        self.hist_index = None;
        self.hist_stash.clear();
    }

    /// Selecting a session: parks the transcript, clears unread and reloads it live.
    fn select(&mut self, id: &str) {
        commit_renaming(self);
        let changed = self.selected != id;
        self.switch_to(id);
        self.draft.focused = true;
        if let Some(session) = self.sessions.iter_mut().find(|session| session.id == id) {
            session.unread = 0;
            if session.status == Status::Unread {
                session.status = Status::Idle;
            }
        }
        if changed
            && self.live.is_some()
            && let Some(chat_id) = self.selected_chat()
        {
            self.loading_chat = Some(chat_id);
            self.dispatch(Job::Open { chat_id });
            self.dispatch(Job::ProjectState { chat_id });
            self.dispatch(Job::FileList { chat_id });
        }
    }

    /// The transcript of `chat_id`: the live vector when selected, otherwise the parked one.
    fn transcript_mut(&mut self, chat_id: i64) -> &mut Vec<Msg> {
        if self.selected_chat() == Some(chat_id) {
            &mut self.messages
        } else {
            self.by_chat.entry(chat_id).or_default()
        }
    }

    fn bump_unread(&mut self, chat_id: i64) {
        if let Some(session) = self.sessions.iter_mut().find(|session| session.chat_id == chat_id) {
            session.unread = session.unread.saturating_add(1);
            if session.status == Status::Idle {
                session.status = Status::Unread;
            }
        }
    }

    fn mark_running(&mut self, chat_id: i64, running: bool) {
        if let Some(session) = self.sessions.iter_mut().find(|session| session.chat_id == chat_id) {
            session.status = if running {
                Status::Busy
            } else if session.unread > 0 {
                Status::Unread
            } else {
                Status::Idle
            };
        }
    }

    fn reconnect(&mut self) {
        self.conn = Conn::Connecting;
        self.notice = None;
        self.dispatch(Job::Boot);
    }

    fn stop_live(&mut self) {
        if let Some(run) = &self.live_run {
            let chat_id = run.chat_id;
            self.dispatch(Job::Cancel { chat_id });
            self.notice = Some("Cancelando…".into());
        }
    }

    /// After a live turn ends, hand the next queued prompt to the worker.
    fn drain_queue(&mut self) -> Vec<Job> {
        if self.live.is_none() || self.live_run.is_some() {
            return Vec::new();
        }
        while !self.queue.is_empty() {
            let (chat_id, text) = self.queue.remove(0);
            if self.sessions.iter().any(|session| session.chat_id == chat_id) {
                if text.trim_start().starts_with('/') {
                    return vec![Job::Command { chat_id, text }];
                }
                return vec![Job::Send { chat_id, text, attachments: Vec::new() }];
            }
            self.notice = Some("Prompt descartado: a sessão foi fechada".into());
        }
        Vec::new()
    }

    fn apply_sessions(&mut self, rows: Vec<SessionRow>) -> Vec<Job> {
        let previous = self.selected_chat();
        self.sessions = rows
            .into_iter()
            .map(|row| Session {
                id: format!("c{}", row.chat_id),
                chat_id: row.chat_id,
                title: row.title,
                subtitle: row.subtitle,
                detail: String::new(),
                status: if row.busy { Status::Busy } else { Status::Idle },
                unread: 0,
            })
            .collect();
        if self.sessions.is_empty() {
            self.selected.clear();
            self.messages.clear();
            self.notice = Some("Nenhuma sessão no daemon".into());
            return Vec::new();
        }
        let target = previous
            .and_then(|chat| self.sessions.iter().find(|session| session.chat_id == chat))
            .map(|session| session.id.clone())
            .unwrap_or_else(|| self.sessions[0].id.clone());
        self.selected = target;
        self.messages.clear();
        self.live_run = None;
        self.progress = None;
        let Some(chat_id) = self.selected_chat() else {
            return Vec::new();
        };
        vec![
            Job::Open { chat_id },
            Job::ProjectState { chat_id },
            Job::FileList { chat_id },
            Job::Models,
            Job::Command { chat_id, text: "/cron list".into() },
        ]
    }

    /// Pure application of one IPC event; returns follow-up jobs for the caller to dispatch.
    fn apply_bridge(&mut self, event: UiEvent) -> Vec<Job> {
        let mut follow = Vec::new();
        match event {
            UiEvent::Conn { online, nas, latency_ms, error, .. } => {
                if online {
                    self.conn = Conn::Online { latency_ms, nas };
                    if self
                        .notice
                        .as_deref()
                        .is_some_and(|notice| notice.starts_with("NAS · offline"))
                    {
                        self.notice = None;
                    }
                } else {
                    let message = error.unwrap_or_else(|| "erro de conexão".into());
                    self.conn = Conn::Offline { error: message.clone() };
                    self.notice = Some(format!("NAS · offline — {message}"));
                }
            }
            UiEvent::SessionsLoaded(rows) => follow.extend(self.apply_sessions(rows)),
            UiEvent::HistoryLoaded { chat_id, rows } => {
                if self.live_run.as_ref().map(|run| run.chat_id) == Some(chat_id) {
                    return follow;
                }
                let messages: Vec<Msg> = rows
                    .into_iter()
                    .map(|row| Msg { user: row.user, text: row.text, review: None })
                    .collect();
                if self.selected_chat() == Some(chat_id) {
                    self.messages = messages;
                    self.failed_at = None;
                    self.last_failed = None;
                    self.loading_chat = None;
                    self.draft.focused = true;
                } else {
                    self.by_chat.insert(chat_id, messages);
                }
            }
            UiEvent::StreamStarted { chat_id, text } => {
                {
                    let transcript = self.transcript_mut(chat_id);
                    transcript.push(Msg { user: true, text, review: None });
                    transcript.push(Msg { user: false, text: String::new(), review: None });
                }
                let msg = self.transcript_mut(chat_id).len().saturating_sub(1);
                self.live_run = Some(LiveRun { chat_id, msg });
                self.mark_running(chat_id, true);
                self.attachments.clear();
                if self.selected_chat() == Some(chat_id) {
                    self.progress = Some("Aurelia trabalhando…".to_owned());
                    self.failed_at = None;
                    self.last_failed = None;
                }
            }
            UiEvent::StreamChunk { chat_id, text } => {
                if self.live_run.as_ref().map(|run| run.chat_id) != Some(chat_id) {
                    return follow;
                }
                let msg = self.live_run.as_ref().map(|run| run.msg).unwrap_or_default();
                if let Some(message) = self.transcript_mut(chat_id).get_mut(msg) {
                    message.text.push_str(&text);
                }
                if self.selected_chat() != Some(chat_id) {
                    self.bump_unread(chat_id);
                }
            }
            UiEvent::StreamMessage { chat_id, text } => {
                if self.live_run.as_ref().map(|run| run.chat_id) != Some(chat_id) {
                    return follow;
                }
                let msg = self.live_run.as_ref().map(|run| run.msg).unwrap_or_default();
                if let Some(message) = self.transcript_mut(chat_id).get_mut(msg) {
                    message.text = text;
                }
            }
            UiEvent::StreamProgress { chat_id, label } => {
                if self.live_run.as_ref().map(|run| run.chat_id) == Some(chat_id)
                    && self.selected_chat() == Some(chat_id)
                {
                    self.progress = Some(label);
                }
            }
            UiEvent::StreamDone { chat_id } => {
                if self.live_run.as_ref().map(|run| run.chat_id) != Some(chat_id) {
                    return follow;
                }
                self.live_run = None;
                self.mark_running(chat_id, false);
                if self.selected_chat() == Some(chat_id) {
                    self.progress = None;
                } else {
                    self.bump_unread(chat_id);
                }
                follow.extend(self.drain_queue());
            }
            UiEvent::StreamCancelled { chat_id } => {
                if self.live_run.as_ref().map(|run| run.chat_id) != Some(chat_id) {
                    return follow;
                }
                if let Some(LiveRun { msg, .. }) = self.live_run.take()
                    && let Some(message) = self.transcript_mut(chat_id).get_mut(msg)
                {
                    if message.text.is_empty() {
                        message.text = "(cancelada)".to_owned();
                    } else {
                        message.text.push_str("\n\n_(cancelada)_");
                    }
                }
                self.mark_running(chat_id, false);
                if self.selected_chat() == Some(chat_id) {
                    self.progress = None;
                }
                self.notice = Some(if self.queue.is_empty() {
                    "Resposta cancelada".to_owned()
                } else {
                    format!("Resposta cancelada · {} na fila", self.queue.len())
                });
            }
            UiEvent::StreamFailed { chat_id, message, retry } => {
                if self.loading_chat == Some(chat_id) {
                    self.loading_chat = None;
                }
                if self.live_run.as_ref().map(|run| run.chat_id) == Some(chat_id) {
                    let run = self.live_run.take();
                    let selected = self.selected_chat() == Some(chat_id);
                    if selected {
                        self.progress = None;
                    }
                    if let Some(run) = run {
                        if self
                            .transcript_mut(chat_id)
                            .get(run.msg)
                            .is_some_and(|msg| msg.text.is_empty())
                            && let Some(msg) = self.transcript_mut(chat_id).get_mut(run.msg)
                        {
                            msg.text = "_(sem resposta)_".to_owned();
                        }
                        if selected {
                            self.failed_at = Some(run.msg);
                        }
                    }
                    self.mark_running(chat_id, false);
                    if selected {
                        self.last_failed = Some(retry);
                        self.notice = Some(format!("Falhou: {message}"));
                    } else {
                        self.bump_unread(chat_id);
                        self.notice = Some(format!("Falhou em outra sessão: {message}"));
                    }
                } else if self.selected_chat() == Some(chat_id) {
                    // The turn never started (dial failure): give the text back, not lose it.
                    self.progress = None;
                    self.last_failed = Some(retry.clone());
                    if self.draft.text.trim().is_empty() {
                        self.draft = TextEdit::new(retry);
                        self.draft.focused = true;
                    }
                    self.notice = Some(format!("Falhou: {message}"));
                } else {
                    self.notice = Some(format!("Falhou em outra sessão: {message}"));
                }
            }
            UiEvent::ProjectLoaded { cwd, model } => {
                self.project = Some(Project { cwd, model });
            }
            UiEvent::FileGenerated { chat_id, file } => {
                if self.sessions.iter().any(|session| session.chat_id == chat_id) {
                    let rows = self.files_by_chat.entry(chat_id).or_default();
                    upsert_file_row(
                        rows,
                        FileRow { name: file.name, path: file.path, size: file.size },
                    );
                }
            }
            UiEvent::FilesLoaded { chat_id, files } => {
                // Responses for a chat the user already left are stale: never apply them to
                // the selected conversation or overwrite another session's cards.
                if self.selected_chat() != Some(chat_id) {
                    return follow;
                }
                let mut rows = Vec::new();
                for file in files {
                    upsert_file_row(
                        &mut rows,
                        FileRow { name: file.name, path: file.path, size: file.size },
                    );
                }
                self.files_by_chat.insert(chat_id, rows);
            }
            UiEvent::ModelsLoaded(models) => {
                self.models = models;
            }
            UiEvent::SessionCreated { chat_id, name } => {
                if !self.sessions.iter().any(|session| session.chat_id == chat_id) {
                    self.sessions.push(Session {
                        id: format!("c{chat_id}"),
                        chat_id,
                        title: name,
                        subtitle: "0 mensagens".into(),
                        detail: String::new(),
                        status: Status::Idle,
                        unread: 0,
                    });
                }
                self.switch_to(&format!("c{chat_id}"));
                self.notice = Some("Sessão criada".into());
                follow.extend([
                    Job::Open { chat_id },
                    Job::ProjectState { chat_id },
                    Job::FileList { chat_id },
                ]);
            }
            UiEvent::SessionDeleted { chat_id } => {
                let was_selected = self.selected_chat() == Some(chat_id);
                self.sessions.retain(|session| session.chat_id != chat_id);
                self.by_chat.remove(&chat_id);
                self.files_by_chat.remove(&chat_id);
                if was_selected {
                    self.live_run = None;
                    self.progress = None;
                    match self.sessions.first().map(|session| session.id.clone()) {
                        Some(first) => {
                            self.switch_to(&first);
                            if let Some(target) = self.selected_chat() {
                                follow.extend([
                                    Job::Open { chat_id: target },
                                    Job::ProjectState { chat_id: target },
                                    Job::FileList { chat_id: target },
                                ]);
                            }
                        }
                        None => {
                            self.selected.clear();
                            self.messages.clear();
                            self.notice = Some("Nenhuma sessão no daemon".into());
                        }
                    }
                }
            }
            UiEvent::SessionRenamed { chat_id, name } => {
                if let Some(session) = self.sessions.iter_mut().find(|session| session.chat_id == chat_id) {
                    session.title = name;
                }
            }
            UiEvent::CommandDone { chat_id, text, kind, data } => {
                match kind.as_str() {
                    "cron_list" => self.cron_jobs = parse_cron_list(&data),
                    "cron_review" => {
                        let review = parse_cron_review(&data);
                        if review.is_some() || !text.trim().is_empty() {
                            self.transcript_mut(chat_id).push(Msg {
                                user: false,
                                text: text.clone(),
                                review,
                            });
                        }
                    }
                    _ => {
                        if !text.trim().is_empty() {
                            self.transcript_mut(chat_id).push(Msg { user: false, text: text.clone(), review: None });
                        }
                        if kind == "error" {
                            self.notice = Some(text);
                        }
                        if kind == "model" {
                            follow.push(Job::ProjectState { chat_id });
                        }
                        if kind == "cron_action" {
                            follow.push(Job::Command { chat_id, text: "/cron list".into() });
                        }
                    }
                }
            }
            UiEvent::DownloadProgress { path, bytes } => {
                self.download_bytes.insert(path.clone(), bytes);
                if !self.downloading.contains(&path) {
                    self.downloading.push(path);
                }
            }
            UiEvent::DownloadDone { path, dest, size } => {
                self.downloading.retain(|entry| entry != &path);
                self.download_bytes.remove(&path);
                self.notice = Some(format!("Salvo em {dest} ({})", human_size(size)));
            }
            UiEvent::DownloadFailed { path, message } => {
                self.downloading.retain(|entry| entry != &path);
                self.download_bytes.remove(&path);
                self.notice = Some(format!("Download falhou: {message}"));
            }
            UiEvent::Failed { message } => {
                if self.loading_chat.is_some() {
                    self.loading_chat = None;
                }
                self.notice = Some(message);
            }
        }
        follow
    }
}

/// Inserts or refreshes one generated file, deduplicating by daemon path.
fn upsert_file_row(rows: &mut Vec<FileRow>, file: FileRow) {
    if let Some(existing) = rows.iter_mut().find(|row| row.path == file.path) {
        *existing = file;
    } else {
        rows.push(file);
    }
}

fn human_size(bytes: u64) -> String {
    const KB: f64 = 1024.0;
    const MB: f64 = 1024.0 * 1024.0;
    if bytes as f64 >= MB {
        format!("{:.1} MB", bytes as f64 / MB)
    } else if bytes as f64 >= KB {
        format!("{:.0} KB", bytes as f64 / KB)
    } else {
        format!("{bytes} B")
    }
}

/// Filters candidate files against the attachment limits: 10 files, 25 MB each.
///
/// Returns the accepted attachments (with their display names) plus a Portuguese error
/// describing the first rejected file, kept in the notice bar.
fn fit_attachments(current: &[Attachment], candidates: Vec<(PathBuf, u64)>) -> (Vec<Attachment>, Option<String>) {
    let mut accepted = Vec::new();
    let mut error = None;
    for (path, size) in candidates {
        if current.len() + accepted.len() >= MAX_ATTACHMENTS {
            error = Some(format!("Limite de {MAX_ATTACHMENTS} anexos"));
            break;
        }
        let name = attachment_name(&path);
        if size > MAX_ATTACHMENT_BYTES {
            error = Some(format!("Arquivo {name} passou de 25 MB"));
            continue;
        }
        accepted.push(Attachment { path, name, size });
    }
    (accepted, error)
}

fn attachment_name(path: &Path) -> String {
    path.file_name()
        .and_then(|name| name.to_str())
        .map(|name| name.to_owned())
        .unwrap_or_else(|| "anexo".to_owned())
}

/// Parses the daemon's `/cron list` payload (`commandresult.CronList`) into rows.
fn parse_cron_list(data: &serde_json::Value) -> Vec<CronRow> {
    let Some(jobs) = data.get("jobs").and_then(|jobs| jobs.as_array()) else {
        return Vec::new();
    };
    jobs.iter()
        .map(|job| {
            let prompt = job["prompt"].as_str().unwrap_or_default().trim();
            let line = prompt.lines().next().unwrap_or_default();
            let title = if line.chars().count() > 48 {
                let head: String = line.chars().take(45).collect();
                format!("{head}...")
            } else {
                line.to_owned()
            };
            CronRow {
                id: job["id"].as_str().unwrap_or_default().to_owned(),
                title: if title.is_empty() { "cron sem prompt".to_owned() } else { title },
                schedule: job["schedule"].as_str().unwrap_or_default().to_owned(),
                active: job["active"].as_bool().unwrap_or(false),
                next: job["next_run_at"].as_str().unwrap_or_default().to_owned(),
                approved: job["approval_recorded"].as_bool().unwrap_or(false),
            }
        })
        .collect()
}

/// Parses the daemon's /cron review payload (commandresult.CronReview). The review card keeps
/// the full job id: it is what the Telegram approval command needs.
fn parse_cron_review(data: &serde_json::Value) -> Option<ReviewCard> {
    let job = data.get("job")?;
    let id = job["id"].as_str().unwrap_or_default().to_owned();
    if id.is_empty() {
        return None;
    }
    Some(ReviewCard {
        id,
        schedule: job["schedule"].as_str().unwrap_or_default().to_owned(),
        prompt: job["prompt"].as_str().unwrap_or_default().to_owned(),
        cwd: job["cwd"].as_str().unwrap_or_default().to_owned(),
        active: job["active"].as_bool().unwrap_or(false),
        last_status: job["last_status"].as_str().unwrap_or_default().to_owned(),
        next_run_at: job["next_run_at"].as_str().unwrap_or_default().to_owned(),
        approved: job["approval_recorded"].as_bool().unwrap_or(false),
    })
}

fn scene_session(_: &mut State) {}

fn scene_streaming(s: &mut State) {
    s.messages = vec![
        Msg { user: true, text: "Revisa o hotfix do IPC e resume o que falta para fechar.".into(), review: None },
        Msg { user: false, text: String::new(), review: None },
    ];
    let full = FAKE_ANSWER.to_owned();
    let shown = 150.min(full.chars().count());
    s.messages[1].text = full.chars().take(shown).collect();
    s.streaming = Some(StreamState { full, shown, msg: 1 });
    let chat_id = s.sessions.first().map(|session| session.chat_id).unwrap_or(-9_001_000);
    s.queue = vec![(chat_id, "E depois roda os testes do daemon?".into())];
    s.notice = None;
}

fn scene_inspector(s: &mut State) {
    s.inspector.set_open(true);
}

fn scene_renamed(s: &mut State) {
    if let Some(first) = s.sessions.first_mut() {
        first.title = "DM principal (renomeada)".into();
    }
}

fn scene_palette(s: &mut State) {
    open_palette(s);
}

/// The cron review card with a pending approval, the state a fresh job shows on the desktop.
fn scene_cron_review(s: &mut State) {
    let card = demo_review_card(&demo_cron_rows()[0]);
    s.messages = vec![
        Msg { user: true, text: format!("/cron review {}", card.id), review: None },
        Msg { user: false, text: String::new(), review: Some(card) },
    ];
}

fn start_streaming(s: &mut State, user_text: String) {
    s.messages.push(Msg { user: true, text: user_text, review: None });
    s.messages.push(Msg { user: false, text: String::new(), review: None });
    let msg = s.messages.len() - 1;
    s.streaming = Some(StreamState { full: FAKE_ANSWER.to_owned(), shown: 0, msg });
}

/// ↑/↓ prompt history over this session's sent user messages, shell-style.
/// Returns false when the caret is not on the first/last line (the editor
/// keeps its own cursor movement) or when there is nothing to step to.
fn history_step(s: &mut State, dir: i32) -> bool {
    let entries: Vec<String> = s.messages.iter().filter(|m| m.user).map(|m| m.text.clone()).collect();
    if entries.is_empty() {
        return false;
    }
    let caret = s.draft.focus.min(s.draft.text.len());
    if dir < 0 {
        if s.draft.text[..caret].contains('\n') {
            return false;
        }
        let index = match s.hist_index {
            None => {
                s.hist_stash = s.draft.text.clone();
                entries.len() - 1
            }
            Some(i) => i.saturating_sub(1),
        };
        s.hist_index = Some(index);
        s.draft = TextEdit::new(entries[index].clone());
    } else if dir > 0 {
        if s.draft.text[caret..].contains('\n') {
            return false;
        }
        let Some(index) = s.hist_index else { return false };
        if index + 1 >= entries.len() {
            s.hist_index = None;
            let stash = std::mem::take(&mut s.hist_stash);
            s.draft = TextEdit::new(stash);
        } else {
            s.hist_index = Some(index + 1);
            s.draft = TextEdit::new(entries[index + 1].clone());
        }
    } else {
        return false;
    }
    s.draft.focused = true;
    true
}

/// The one send path: the composer's Enter and the card's Enviar button both land here.
fn send_draft(s: &mut State) {
    let text = s.draft.text.trim().to_owned();
    if text.is_empty() {
        s.notice = Some("Digite uma mensagem".into());
        return;
    }
    s.hist_index = None;
    s.hist_stash.clear();
    if s.live.is_some() {
        if s.loading_chat.is_some() && s.loading_chat == s.selected_chat() {
            s.notice = Some("Carregando histórico…".into());
            return;
        }
        if s.live_run.is_some() {
            if !s.attachments.is_empty() {
                // Queued prompts carry text only: refuse instead of silently dropping files.
                s.notice = Some("Anexe após o turno atual".into());
                return;
            }
            let chat_id = s.selected_chat().unwrap_or(-9_001_000);
            s.queue.push((chat_id, text));
            s.draft = TextEdit::new("");
            s.draft.focused = true;
            s.notice = Some("Na fila".into());
            return;
        }
        let Some(chat_id) = s.selected_chat() else {
            s.notice = Some("Nenhuma sessão selecionada".into());
            return;
        };
        if text.starts_with('/') {
            if !s.attachments.is_empty() {
                s.notice = Some("Comandos não levam anexos".into());
                return;
            }
            s.draft = TextEdit::new("");
            s.draft.focused = true;
            s.notice = None;
            s.dispatch(Job::Command { chat_id, text });
            return;
        }
        let attachments: Vec<PathBuf> = s.attachments.iter().map(|item| item.path.clone()).collect();
        s.draft = TextEdit::new("");
        s.draft.focused = true;
        s.notice = None;
        s.failed_at = None;
        s.last_failed = None;
        s.dispatch(Job::Send { chat_id, text, attachments });
        return;
    }
    let demo_attachments = !s.attachments.is_empty();
    if s.streaming.is_some() {
        let chat_id = s.selected_chat().unwrap_or(-9_001_000);
        s.queue.push((chat_id, text));
        s.draft = TextEdit::new("");
        s.draft.focused = true;
        s.notice = Some(if demo_attachments { "demo: anexos ignorados" } else { "Na fila" }.to_owned());
        if demo_attachments {
            s.attachments.clear();
        }
        return;
    }
    s.draft = TextEdit::new("");
    s.draft.focused = true;
    s.notice = if demo_attachments {
        Some("demo: anexos ignorados".into())
    } else {
        None
    };
    if demo_attachments {
        s.attachments.clear();
    }
    start_streaming(s, text);
}

/// Resends the prompt of a failed live turn through the normal send path.
fn retry_failed(s: &mut State) {
    let Some(text) = s.last_failed.take() else { return };
    s.failed_at = None;
    s.draft = TextEdit::new(text.as_str());
    s.draft.focused = true;
    send_draft(s);
}

/// One streaming tick: reveal ~3 more chars, or finish and drain one queued prompt.
fn tick(s: &mut State) -> bool {
    let Some(st) = s.streaming.as_ref() else { return false };
    let (msg, shown) = (st.msg, st.shown);
    let total = st.full.chars().count();
    let full = st.full.clone();
    if shown < total {
        let next = (shown + 3).min(total);
        let prefix: String = full.chars().take(next).collect();
        if let Some(m) = s.messages.get_mut(msg) {
            m.text = prefix;
        }
        if let Some(st) = s.streaming.as_mut() {
            st.shown = next;
        }
        return true;
    }
    s.streaming = None;
    if !s.queue.is_empty() {
        let (_, text) = s.queue.remove(0);
        start_streaming(s, text);
    }
    true
}

fn poll(s: &mut State, _: f64, _: &mut Tx) -> bool {
    tick(s)
}

fn open_link(s: &mut State, url: &str) {
    let allowed = url.starts_with("https://") || url.starts_with("http://") || url.starts_with("mailto:");
    s.notice = Some(if allowed { format!("Abrindo link: {url}") } else { format!("Link bloqueado: {url}") });
}

fn new_session(s: &mut State) {
    if s.live.is_some() {
        s.dispatch(Job::CreateSession { name: "Nova sessão".into() });
        s.notice = Some("Criando sessão…".into());
        return;
    }
    s.next_id += 1;
    let id = format!("s{}", s.next_id);
    let n = s.sessions.len() + 1;
    s.sessions.push(Session {
        id: id.clone(),
        chat_id: -9_001_000 - s.next_id as i64,
        title: format!("Nova sessão {n}"),
        subtitle: "~/aurelia".into(),
        detail: "agora".into(),
        status: Status::Idle,
        unread: 0,
    });
    s.selected = id;
    s.messages.clear();
    s.notice = Some("Nova sessão criada".into());
}

// ---------------------------------------------------------------- palette / slash

fn palette_items(s: &State) -> Vec<PaletteItem> {
    let sessions = s.sessions.iter().map(|session| PaletteItem::Session(session.chat_id));
    let commands = SLASH.iter().map(|(command, _)| PaletteItem::Command(command));
    let actions = ["Nova sessão", "Reconectar", "Alternar painel lateral"]
        .into_iter()
        .map(PaletteItem::Action);
    sessions.chain(commands).chain(actions).collect()
}

fn palette_item_label(s: &State, item: &PaletteItem) -> String {
    match item {
        PaletteItem::Session(chat_id) => s
            .sessions
            .iter()
            .find(|session| session.chat_id == *chat_id)
            .map(|session| session.title.clone())
            .unwrap_or_default(),
        PaletteItem::Command(command) => (*command).to_owned(),
        PaletteItem::Action(action) => (*action).to_owned(),
    }
}

fn palette_item_hint(item: &PaletteItem) -> &'static str {
    match item {
        PaletteItem::Session(_) => "sessão",
        PaletteItem::Command(command) => SLASH
            .iter()
            .find(|(known, _)| known == command)
            .map(|(_, hint)| *hint)
            .unwrap_or("comando"),
        PaletteItem::Action(_) => "ação",
    }
}

/// Case-insensitive substring filter; an empty query keeps every item.
fn filter_palette(s: &State, items: Vec<PaletteItem>, query: &str) -> Vec<PaletteItem> {
    let query = query.trim().to_lowercase();
    if query.is_empty() {
        return items;
    }
    items
        .into_iter()
        .filter(|item| palette_item_label(s, item).to_lowercase().contains(&query))
        .collect()
}

/// The term typed after `/`, while the draft is still a bare command word.
#[derive(Clone, Debug, PartialEq)]
struct SlashHit {
    /// Full draft text after accepting.
    draft: String,
    label: String,
    hint: String,
}

/// Slash completions for the current draft: first the command word, then —
/// after the space — /cron subcommands or /model ids from the live catalog.
fn slash_hits(draft: &str, models: &[ModelEntry]) -> Vec<SlashHit> {
    let trimmed = draft.trim_start();
    let Some(rest) = trimmed.strip_prefix('/') else { return Vec::new() };
    if !rest.contains(char::is_whitespace) {
        let term = rest.to_lowercase();
        return SLASH
            .iter()
            .filter(|(command, _)| command.trim_start_matches('/').to_lowercase().starts_with(&term))
            .map(|(command, hint)| SlashHit {
                draft: format!("{command} "),
                label: (*command).to_owned(),
                hint: (*hint).to_owned(),
            })
            .collect();
    }
    let Some((head, arg)) = trimmed.split_once(' ') else { return Vec::new() };
    if arg.contains(char::is_whitespace) {
        return Vec::new();
    }
    let arg = arg.to_lowercase();
    match head {
        "/cron" => [("list", "Listar jobs"), ("review <id>", "Detalhes + estado de aprovação"), ("pause <id>", "Pausar job"), ("resume <id>", "Retomar job"), ("del <id>", "Apagar job")]
            .iter()
            .filter(|(sub, _)| sub.split(' ').next().unwrap_or(sub).starts_with(&arg))
            .map(|(sub, hint)| SlashHit {
                draft: format!("/cron {sub} "),
                label: format!("/cron {sub}"),
                hint: (*hint).to_owned(),
            })
            .collect(),
        "/model" => models
            .iter()
            .filter(|m| m.id.to_lowercase().starts_with(&arg) || m.provider.to_lowercase().starts_with(&arg))
            .map(|m| SlashHit {
                draft: format!("/model {}", m.id),
                label: m.id.clone(),
                hint: m.provider.clone(),
            })
            .collect(),
        _ => Vec::new(),
    }
}

fn slash_open(s: &State) -> bool {
    !slash_hits(&s.draft.text, &s.models).is_empty() && s.draft.text.len() != s.slash_dismissed_for
}

fn accept_slash_hit(s: &mut State, hit: &SlashHit) {
    s.draft = TextEdit::new(hit.draft.clone());
    s.draft.focused = true;
    s.slash_index = 0;
}

fn open_palette(s: &mut State) {
    s.palette_open = true;
    s.palette_edit = TextEdit::new("");
    s.palette_edit.focused = true;
    s.palette_index = 0;
}

fn close_palette(s: &mut State) {
    s.palette_open = false;
    s.palette_edit.focused = false;
    s.draft.focused = true;
}

fn palette_activate(s: &mut State, item: PaletteItem) {
    s.palette_open = false;
    s.palette_edit.focused = false;
    match item {
        PaletteItem::Session(chat_id) => {
            let target = s
                .sessions
                .iter()
                .find(|session| session.chat_id == chat_id)
                .map(|session| session.id.clone());
            if let Some(id) = target {
                s.select(&id);
            }
            s.draft.focused = true;
        }
        PaletteItem::Command(command) => {
            if s.live.is_some() {
                // The composer draft stays intact: a command from the palette is not a send.
                if let Some(chat_id) = s.selected_chat() {
                    s.dispatch(Job::Command { chat_id, text: command.to_owned() });
                }
                s.draft.focused = true;
            } else {
                s.notice = Some(format!("demo: {command}"));
            }
        }
        PaletteItem::Action(action) => {
            match action {
                "Nova sessão" => new_session(s),
                "Reconectar" => s.reconnect(),
                "Alternar painel lateral" => s.sidebar.toggle(),
                _ => {}
            }
            s.draft.focused = true;
        }
    }
}

/// Removes a session after confirmation, reusing the live/demo close flows.
fn delete_session(s: &mut State, chat_id: i64) {
    s.confirm_delete = None;
    if s.live.is_some() {
        s.dispatch(Job::DeleteSession { chat_id });
        s.notice = Some("Apagando sessão…".into());
        return;
    }
    if s.sessions.len() <= 1 {
        return;
    }
    let Some(index) = s.sessions.iter().position(|session| session.chat_id == chat_id) else { return };
    let removed = s.sessions.remove(index);
    s.by_chat.remove(&chat_id);
    if s.selected == removed.id {
        if let Some(next) = s.sessions.get(index.min(s.sessions.len() - 1)) {
            let id = next.id.clone();
            s.switch_to(&id);
        } else {
            s.selected.clear();
            s.messages.clear();
        }
    }
    s.notice = Some("Sessão apagada".into());
}

/// Ends a pending sidebar rename: applies the typed title locally and, live,
/// asks the daemon to rename. Idempotent (second call is a no-op) so the editor's
/// own submit and our capture/select commits can all fire safely.
fn commit_renaming(s: &mut State) {
    let Some(id) = s.renaming.take() else { return };
    let title = s.rename.text.trim().to_owned();
    if title.is_empty() {
        return;
    }
    let mut chat_id = None;
    if let Some(x) = s.sessions.iter_mut().find(|x| x.id == id) {
        x.title = title.clone();
        chat_id = Some(x.chat_id);
    }
    if s.live.is_some()
        && let Some(chat_id) = chat_id
    {
        s.dispatch(Job::RenameSession { chat_id, name: title });
    }
}

fn session_row(s: &State, i: usize, k: &Kit) -> El {
    let session = &s.sessions[i];
    let id = session.id.clone();
    let mut r = SidebarRow::new(session.title.clone())
        .height(ROW)
        .subtitle(session.subtitle.clone())
        .detail(session.detail.clone())
        .selected(s.selected == session.id)
        .on_select({
            let id = id.clone();
            move |s: &mut State, _| s.select(&id)
        })
        .on_close({
            let id = id.clone();
            move |s: &mut State, _| {
                if let Some(chat_id) = s.sessions.iter().find(|x| x.id == id).map(|x| x.chat_id) {
                    s.confirm_delete = Some(chat_id);
                }
            }
        })
        .on_double_click({
            let id = id.clone();
            move |s: &mut State, _| {
                let title = s.sessions.iter().find(|x| x.id == id).map(|x| x.title.clone()).unwrap_or_default();
                s.rename = TextEdit::new(title);
                s.rename.anchor = 0;
                s.rename.focused = true;
                s.renaming = Some(id.clone());
            }
        });
    match session.status {
        // TEMP (rev 798164a): RowStatus::Busy usa Spinner/dot_cycle, que panica no
        // macOS 27 (issue upstream #5908; fix no PR #5917 ainda nao mergeado).
        // Restaurar Busy quando o pin subir para um rev pos-merge do #5917.
        Status::Busy => r = r.status(RowStatus::Attention),
        Status::Unread => r = r.status(RowStatus::Unread),
        Status::Idle => {}
    }
    if s.renaming.as_deref() == Some(session.id.as_str()) {
        r = r.renaming(
            &s.rename,
            |s: &mut State| &mut s.rename,
            |s: &mut State, _| commit_renaming(s),
            |s: &mut State, _| s.renaming = None,
        );
    }
    r.build(k).key(session.id.clone())
}

/// Sidebar footer: the connection dot and the short daemon state.
fn connector(s: &State, k: &Kit) -> El {
    let (color, label) = match &s.conn {
        Conn::Demo => (k.c.success.fg, "NAS · conectado".to_owned()),
        Conn::Connecting => (k.c.text_faint, "NAS · conectando…".to_owned()),
        Conn::Online { latency_ms, nas } => {
            let mut label = if *nas { "NAS · conectado".to_owned() } else { "local · conectado".to_owned() };
            if let Some(millis) = latency_ms {
                label.push_str(&format!(" · {millis} ms"));
            }
            (k.c.success.fg, label)
        }
        Conn::Offline { error } => (k.c.danger.fg, format!("NAS · offline — {error}")),
    };
    row()
        .w_full()
        .px(8.0)
        .py(6.0)
        .gap(6.0)
        .center_y()
        .child(el().size(6.0, 6.0).radius(3.0).fill(color))
        .child(text(label).font(k.ty.small).color(k.c.text_faint).wrap())
}

fn sidebar(s: &State, k: &Kit) -> El {
    let footer = col().w_full().gap(4.0).child(
        SidebarRow::new("Ajustes")
            .icon(&SLIDERS)
            .height(32.0)
            .on_select(|s: &mut State, _| s.inspector.toggle())
            .build(k)
            .key("settings"),
    ).child(connector(s, k));
    let mut sb = Sidebar::new()
        .label("Sessões")
        .inset(0.0)
        .header_gap(4.0)
        .header_padding(0.0, 16.0)
        .row_gap(GAP)
        .header(
            SidebarRow::new("Nova sessão")
                .icon(&PLUS)
                .detail("⌘N")
                .height(32.0)
                .on_select(|s: &mut State, _| new_session(s))
                .build(k)
                .key("new"),
        )
        .header(
            SidebarRow::new("Buscar")
                .icon(&SEARCH)
                .detail("⌘K")
                .height(32.0)
                .on_select(|s: &mut State, _| s.notice = Some("Busca global chega no P2".into()))
                .build(k)
                .key("search"),
        )
        .footer(footer);
    // The first session is pinned; the rest live under "Sessões". Rows keep their real index.
    let pinned: Vec<El> = (0..s.sessions.len().min(1)).map(|i| session_row(s, i, k)).collect();
    let rest: Vec<El> = (1..s.sessions.len()).map(|i| session_row(s, i, k)).collect();
    if !pinned.is_empty() {
        sb = sb.section(SidebarSection::new("Fixadas").rows(pinned));
    }
    if !rest.is_empty() {
        sb = sb.section(SidebarSection::new("Sessões").rows(rest));
    }
    sb.build(k)
}

// ---------------------------------------------------------------- tabs

fn tab_status(status: Status) -> Option<TabItemStatus> {
    match status {
        Status::Busy => Some(TabItemStatus::Busy),
        Status::Unread => Some(TabItemStatus::Unread),
        Status::Idle => None,
    }
}

fn tab_select(s: &mut State, id: &str, _: &mut Tx) {
    s.select(id);
}

fn tab_close(s: &mut State, id: &str, _: &mut Tx) {
    if let Some(chat_id) = s.sessions.iter().find(|x| x.id == id).map(|x| x.chat_id) {
        s.confirm_delete = Some(chat_id);
    }
}

fn tab_reorder(s: &mut State, r: TabReorder, _: &mut Tx) {
    if r.from >= s.sessions.len() || r.to >= s.sessions.len() || r.from == r.to {
        return;
    }
    let moved = s.sessions.remove(r.from);
    s.sessions.insert(r.to, moved);
}

fn tab_strip(s: &State, k: &Kit, width: Option<f32>) -> El {
    let items: Vec<TabItem<State>> = s
        .sessions
        .iter()
        .map(|x| {
            TabItem::new(x.id.as_str(), x.title.as_str())
                .icon(&rune_theme_opencode::icons::COMMENT)
                .status(tab_status(x.status))
        })
        .collect();
    let mut fingerprint: u64 = 0xcbf2_9ce4_8422_2325;
    for session in &s.sessions {
        for byte in session.id.bytes().chain(session.title.bytes()) {
            fingerprint ^= u64::from(byte);
            fingerprint = fingerprint.wrapping_mul(0x0000_0100_0000_01b3);
        }
    }
    // O titulo vive no estado retido do strip por id: trocar a key quando um titulo
    // muda forca a remontagem das abas (o rename da sidebar reflete na hora).
    let strip = TabStrip::new(format!("sessions-{fingerprint:x}"), TabOrientation::Horizontal)
        .tabs(items)
        .active(Some(s.selected.as_str()))
        .viewport_width(width)
        .drag_state(&s.tab_drag, |s: &mut State| &mut s.tab_drag)
        .close_icon(&rune_theme_opencode::icons::XMARK_SMALL)
        .on_select(tab_select)
        .on_close(tab_close)
        .on_reorder(tab_reorder)
        .build(k);
    row().key(format!("tabstrip-{fingerprint:x}")).w_full().px(12.0).py(8.0).h(40.0).center_y().child(strip)
}

// ---------------------------------------------------------------- transcript

fn message_label(label: &str, k: &Kit) -> El {
    text(label.to_owned()).font(k.ty.small_medium).color(k.c.text_faint)
}

fn user_block(m: &Msg, k: &Kit) -> El {
    col()
        .w_full()
        .padding(12.0)
        .radius(k.radius.md)
        .fill(k.c.layer_01)
        .border(1.0, k.c.border_weak)
        .child(text(m.text.clone()).selectable(true).font(k.ty.body).color(k.c.text_base).wrap())
}

fn assistant_block(m: &Msg, i: usize, k: &Kit) -> El {
    Markdown::new(m.text.clone()).on_link(open_link).selectable(true).build(k).key(format!("md-{i}"))
}

fn review_field(label: &str, value: String, k: &Kit) -> El {
    row()
        .w_full()
        .gap(6.0)
        .child(text(label.to_owned()).font(k.ty.small).color(k.c.text_muted))
        .child(text(value).selectable(true).font(k.ty.small).color(k.c.text_base).wrap())
}

/// The approval state card of one cron job. Approval is Telegram-only by design
/// (cmd/aurelia/cron_cli.go): the card reports the state and points at the private chat.
fn review_card(card: &ReviewCard, k: &Kit) -> El {
    let status = format!(
        "{} · último estado: {}",
        if card.active { "ativo" } else { "pausado" },
        if card.last_status.is_empty() { "—" } else { card.last_status.as_str() }
    );
    let mut body = col()
        .w_full()
        .gap(8.0)
        .padding(12.0)
        .radius(k.radius.lg)
        .fill(k.c.layer_01)
        .border(1.0, k.c.border_base)
        .child(
            text(format!("Cron job {}", card.id))
                .font(k.ty.mono)
                .color(k.c.text_base)
                .wrap(),
        )
        .child(review_field("Schedule", card.schedule.clone(), k));
    if !card.cwd.is_empty() {
        body = body.child(review_field("CWD", card.cwd.clone(), k));
    }
    body = body.child(review_field("Ativo", status, k));
    if !card.next_run_at.is_empty() {
        body = body.child(review_field("Próximo run", card.next_run_at.clone(), k));
    }
    if !card.prompt.is_empty() {
        body = body.child(
            col()
                .w_full()
                .gap(3.0)
                .child(text("Prompt".to_owned()).font(k.ty.small_medium).color(k.c.text_muted))
                .child(text(card.prompt.clone()).font(k.ty.small).color(k.c.text_base).wrap()),
        );
    }
    if card.approved {
        body = body.child(
            text("✓ Aprovado — pode executar no horário agendado.".to_owned())
                .font(k.ty.small)
                .color(k.c.success.fg)
                .wrap(),
        );
        return body.key("review-card");
    }
    let command = format!("/cron review {}", card.id);
    let copy = command.clone();
    body = body
        .child(
            col()
                .w_full()
                .gap(6.0)
                .padding(10.0)
                .radius(k.radius.md)
                .fill(k.c.layer_02)
                .border(1.0, k.c.warning.fg)
                .child(
                    text("Aprovação pendente".to_owned())
                        .font(k.ty.small_medium)
                        .color(k.c.warning.fg),
                )
                .child(
                    text("Aprove no Telegram, na conversa privada com o bot:".to_owned())
                        .font(k.ty.small)
                        .color(k.c.text_muted)
                        .wrap(),
                )
                .child(
                    row()
                        .w_full()
                        .gap(8.0)
                        .center_y()
                        .child(text(command).font(k.ty.mono).color(k.c.text_base).wrap())
                        .child(
                            Button::new("Copiar comando")
                                .variant(ButtonVariant::Ghost)
                                .control_size(ControlSize::Small)
                                .on_press(move |s: &mut State, tx: &mut Tx| {
                                    tx.copy(copy.clone());
                                    s.notice = Some("Copiado".into());
                                })
                                .build(k)
                                .key("review-copy"),
                        ),
                )
                .child(
                    text("É lá que aparece o botão Aprovar (a revisão expira em 5 min).".to_owned())
                        .font(k.ty.small)
                        .color(k.c.text_faint)
                        .wrap(),
                ),
        );
    body.key("review-card")
}

fn copy_button(text: String, key: String, k: &Kit) -> El {
    IconButton::new(k.glyph.copy)
        .variant(IconButtonVariant::GhostMuted)
        .label("Copiar mensagem")
        .on_press(move |s: &mut State, tx: &mut Tx| {
            tx.copy(text.clone());
            s.notice = Some("Copiado".into());
        })
        .build(k)
        .key(key)
}

fn retry_row(k: &Kit) -> El {
    row()
        .w_full()
        .gap(8.0)
        .center_y()
        .child(text("A resposta falhou".to_owned()).font(k.ty.small).color(k.c.danger.fg))
        .child(
            Button::new("Tentar de novo")
                .variant(ButtonVariant::Outline)
                .control_size(ControlSize::Small)
                .on_press(|s: &mut State| retry_failed(s))
                .build(k)
                .key("retry"),
        )
}

fn message_block(m: &Msg, i: usize, retry: bool, k: &Kit) -> El {
    let mut block = col()
        .key(format!("msg-{i}"))
        .w_full()
        .gap(6.0)
        .child(message_label(if m.user { "Você" } else { "Aurelia" }, k));
    if m.user {
        block = block.child(user_block(m, k));
    } else if let Some(card) = &m.review {
        block = block.child(review_card(card, k));
    } else {
        block = block.child(assistant_block(m, i, k));
    }
    if !m.text.is_empty() {
        block = block.child(row().w_full().child(copy_button(m.text.clone(), format!("copy-{i}"), k)));
    }
    if retry {
        block = block.child(retry_row(k));
    }
    block
}

fn transcript(s: &State, k: &Kit) -> El {
    let loading = s.loading_chat.is_some() && s.loading_chat == s.selected_chat();
    let empty = |label: &str, k: &Kit| {
        col()
            .key("transcript-empty")
            .w_full()
            .max_w(COLUMN)
            .min_w(0.0)
            .padding(48.0)
            .items_center()
            .child(text(label.to_owned()).font(k.ty.ui).color(k.c.text_faint))
    };
    let content = if s.live.is_some() && s.sessions.is_empty() && matches!(s.conn, Conn::Connecting) {
        empty("Conectando ao daemon…", k)
    } else if s.live.is_some() && s.sessions.is_empty() {
        empty("Nenhuma sessão ainda", k).gap(12.0).child(
            Button::new("Nova sessão")
                .variant(ButtonVariant::Contrast)
                .on_press(|s: &mut State| new_session(s))
                .build(k)
                .key("empty-new"),
        )
    } else if loading {
        empty("Carregando histórico…", k)
    } else if s.messages.is_empty() {
        empty("Conversa nova — mande a primeira mensagem.", k)
    } else {
        s.messages.iter().enumerate().fold(
            col().key("transcript-list").w_full().max_w(COLUMN).min_w(0.0).gap(18.0),
            |c, (i, m)| c.child(message_block(m, i, s.failed_at == Some(i), k)),
        )
    };
    let files = s.selected_files();
    let column = if files.is_empty() {
        content
    } else {
        let cards = files.iter().enumerate().fold(
            col().key("transcript-files").w_full().gap(8.0),
            |c, (i, file)| c.child(generated_row(s, file, i, true, k)),
        );
        col()
            .key("transcript-content")
            .w_full()
            .max_w(COLUMN)
            .min_w(0.0)
            .gap(12.0)
            .child(content)
            .child(cards)
    };
    col()
        .key("transcript")
        .w_full()
        .grow(1.0)
        .shrink()
        .min_h(0.0)
        .padding(24.0)
        .items_center()
        .scroll(ScrollSpec { stick_bottom: true })
        .child(column)
}

fn queue_strip(s: &State, k: &Kit) -> El {
    s.queue.iter().enumerate().fold(col().w_full().gap(2.0), |c, (n, (_, q))| {
        c.child(
            text(format!("Na fila: {q}"))
                .key(format!("queue-{n}"))
                .font(k.ty.small)
                .color(k.c.text_muted)
                .wrap(),
        )
    })
}

// ---------------------------------------------------------------- composer

/// The composer's model chip: a real Select over the daemon catalog (fake in the demo).
fn model_select(s: &State, k: &Kit, layer: &mut Vec<El>) -> El {
    let mut labels: Vec<String> = s.models.iter().map(|model| model.id.clone()).collect();
    if labels.is_empty() {
        labels.push("modelo".into());
    }
    let current = if s.live.is_some() {
        let live = s.project.as_ref().map(|project| project.model.clone()).unwrap_or_default();
        if live.is_empty() {
            None
        } else if let Some(model) = s
            .models
            .iter()
            .find(|model| live == model.id || live == format!("{}/{}", model.provider, model.id))
        {
            Some(model.id.clone())
        } else {
            Some(live)
        }
    } else if s.demo_model.is_empty() {
        None
    } else {
        Some(s.demo_model.clone())
    };
    let label = current.clone().unwrap_or_else(|| "modelo".to_owned());
    Select::new("model", &labels)
        .label("Modelo")
        .placeholder("modelo")
        .current(current.as_deref())
        .current_label(Some(label))
        .open_state(&s.model_picker, |s: &mut State| &mut s.model_picker)
        .on_choose(|s: &mut State, id: &str, _: &mut Tx| {
            if s.live.is_some() {
                if let Some(chat_id) = s.selected_chat() {
                    s.dispatch(Job::Command { chat_id, text: format!("/model {id}") });
                    s.notice = Some(format!("Trocando para {id}…"));
                }
            } else {
                s.demo_model = id.to_owned();
                s.notice = Some(format!("modelo: {id} (demo)"));
            }
        })
        .build(k, layer)
}

/// Staged attachment chips above the composer field, with the n/10 counter.
fn attachment_chips(s: &State, k: &Kit) -> Option<El> {
    if s.attachments.is_empty() {
        return None;
    }
    let mut list = col()
        .w_full()
        .gap(3.0)
        .child(
            row()
                .w_full()
                .justify_end()
                .child(
                    text(format!("{}/{MAX_ATTACHMENTS}", s.attachments.len()))
                        .font(k.ty.small)
                        .color(k.c.text_faint),
                ),
        );
    for (i, attachment) in s.attachments.iter().enumerate() {
        let remove = attachment.path.clone();
        list = list.child(
            row()
                .w_full()
                .gap(8.0)
                .center_y()
                .justify_between()
                .child(text(attachment.name.clone()).font(k.ty.small).color(k.c.text_muted).wrap())
                .child(
                    row()
                        .gap(6.0)
                        .center_y()
                        .child(text(human_size(attachment.size)).font(k.ty.small).color(k.c.text_faint))
                        .child(
                            IconButton::new(&rune_theme_opencode::icons::XMARK_SMALL)
                                .variant(IconButtonVariant::GhostMuted)
                                .label("Remover anexo")
                                .on_press(move |s: &mut State, _: &mut Tx| {
                                    s.attachments.retain(|item| item.path != remove)
                                })
                                .build(k)
                                .key(format!("attach-remove-{i}")),
                        ),
                ),
        );
    }
    Some(list)
}

/// Stages dropped or picked files under the attachment limits, reporting the outcome.
fn stage_attachments(s: &mut State, paths: Vec<PathBuf>) {
    if paths.is_empty() {
        return;
    }
    let candidates: Vec<(PathBuf, u64)> = paths
        .into_iter()
        .map(|path| {
            let size = std::fs::metadata(&path).map(|meta| meta.len()).unwrap_or(0);
            (path, size)
        })
        .collect();
    let (accepted, error) = fit_attachments(&s.attachments, candidates);
    let added = accepted.len();
    s.attachments.extend(accepted);
    s.notice = Some(match error {
        Some(error) => error,
        None => format!("{added} anexo(s) · {}/{MAX_ATTACHMENTS}", s.attachments.len()),
    });
}

/// Opens the native multi-file picker and stages the accepted files.
fn attach_files(_: &mut State, tx: &mut Tx) {
    let options = FileDialogOptions { title: "Anexar arquivos".into(), ..Default::default() };
    tx.open_files(options, |s: &mut State, result, _: &mut Tx| match result {
        Ok(Some(paths)) => stage_attachments(s, paths),
        Ok(None) => {}
        Err(error) => s.notice = Some(format!("Não foi possível abrir o seletor: {error}")),
    });
}

fn slash_menu(s: &State, k: &Kit) -> Option<El> {
    if !slash_open(s) {
        return None;
    }
    let hits = slash_hits(&s.draft.text, &s.models);
    let selected = s.slash_index.min(hits.len().saturating_sub(1));
    let rows = hits.iter().enumerate().fold(col().w_full().gap(1.0), |c, (i, hit)| {
        let label = hit.label.clone();
        let hint = hit.hint.clone();
        let hit = hit.clone();
        let mut item = row()
            .w_full()
            .px(10.0)
            .py(5.0)
            .gap(10.0)
            .center_y()
            .radius(k.radius.sm)
            .on_press(move |s: &mut State, _: &mut Tx| accept_slash_hit(s, &hit))
            .child(text(label).font(k.ty.small_medium).color(k.c.text_base))
            .child(el().grow(1.0))
            .child(text(hint).font(k.ty.small).color(k.c.text_faint));
        if i == selected {
            item = item.fill(k.c.layer_03);
        }
        c.child(item)
    });
    Some(
        col()
            .w_full()
            .padding(6.0)
            .gap(2.0)
            .radius(k.radius.md)
            .fill(k.c.layer_01)
            .border(1.0, k.c.border_weak)
            .child(rows),
    )
}

fn offline_banner(s: &State, k: &Kit) -> Option<El> {
    let Conn::Offline { error } = &s.conn else { return None };
    if s.live.is_none() {
        return None;
    }
    Some(
        col()
            .w_full()
            .gap(6.0)
            .padding(10.0)
            .radius(k.radius.md)
            .fill(k.c.layer_01)
            .border(1.0, k.c.danger.fg)
            .child(
                row()
                    .w_full()
                    .gap(8.0)
                    .center_y()
                    .child(text(error.clone()).font(k.ty.small).color(k.c.danger.fg).wrap())
                    .child(el().grow(1.0))
                    .child(
                        Button::new("Reconectar")
                            .variant(ButtonVariant::Outline)
                            .control_size(ControlSize::Small)
                            .on_press(|s: &mut State| s.reconnect())
                            .build(k)
                            .key("offline-reconnect"),
                    ),
            )
            .child(
                text("Confira o túnel SSH com o NAS (nas.sock).".to_owned())
                    .font(k.ty.small)
                    .color(k.c.text_faint)
                    .wrap(),
            ),
    )
}

fn drop_card(k: &Kit) -> El {
    row()
        .w_full()
        .justify_center()
        .padding(14.0)
        .radius(k.radius.lg)
        .fill(k.c.layer_01)
        .border(1.0, k.c.border_base)
        .child(text("Solte para anexar".to_owned()).font(k.ty.ui).color(k.c.text_muted))
        .key("drop-card")
}

fn composer(s: &State, k: &Kit, model_trigger: El) -> El {
    let field = TextArea::new(&s.draft)
        .auto_grow(1, 5)
        .plain()
        .width(None)
        .placeholder("Mensagem para a Aurelia… (Enter envia · Shift+Enter quebra linha)")
        .on_edit(|s: &mut State| &mut s.draft)
        .on_key_preview(|s: &mut State, ev: &KeyEvent, _: &mut Tx| {
            if slash_open(s) {
                let hits = slash_hits(&s.draft.text, &s.models);
                let len = hits.len();
                match ev.key {
                    Key::Down => {
                        s.slash_index = step_index(s.slash_index, len, 1);
                        return true;
                    }
                    Key::Up => {
                        s.slash_index = step_index(s.slash_index, len, -1);
                        return true;
                    }
                    Key::Tab | Key::Enter if ev.key == Key::Tab || !ev.mods.shift => {
                        let index = s.slash_index.min(len.saturating_sub(1));
                        if let Some(hit) = hits.get(index) {
                            let hit = hit.clone();
                            accept_slash_hit(s, &hit);
                        }
                        return true;
                    }
                    Key::Escape => {
                        s.slash_dismissed_for = s.draft.text.len();
                        return true;
                    }
                    _ => {}
                }
            }
            if (ev.key == Key::Up && history_step(s, -1)) || (ev.key == Key::Down && history_step(s, 1)) {
                return true;
            }
            if ev.key == Key::Enter && !ev.mods.shift {
                send_draft(s);
                return true;
            }
            false
        })
        .build(k)
        .key("composer-field");
    let attach = Button::new("Anexar")
        .variant(ButtonVariant::Ghost)
        .on_press(|s: &mut State, tx: &mut Tx| attach_files(s, tx))
        .build(k)
        .key("attach");
    let submit = if s.live_run.is_some() {
        Button::new("Parar")
            .variant(ButtonVariant::Danger)
            .on_press(|s: &mut State| s.stop_live())
            .build(k)
            .key("stop")
    } else {
        Button::new("Enviar")
            .variant(ButtonVariant::Contrast)
            .on_press(|s: &mut State| send_draft(s))
            .build(k)
            .key("send")
    };
    let actions = row()
        .w_full()
        .gap(6.0)
        .center_y()
        .child(attach)
        .child(model_trigger)
        .child(el().grow(1.0))
        .child(submit);
    let mut card = col()
        .w_full()
        .padding(10.0)
        .gap(8.0)
        .radius(k.radius.lg)
        .fill(k.c.layer_01)
        .border(1.0, k.c.border_base)
        .child(field);
    if let Some(chips) = attachment_chips(s, k) {
        card = card.child(chips);
    }
    let card = card.child(actions);
    let mut inner = col().w_full().max_w(COLUMN).min_w(0.0).gap(8.0);
    if !s.queue.is_empty() {
        inner = inner.child(queue_strip(s, k));
    }
    if let Some(banner) = offline_banner(s, k) {
        inner = inner.child(banner);
    }
    if let Some(menu) = slash_menu(s, k) {
        inner = inner.child(menu);
    }
    if s.drop_over {
        inner = inner.child(drop_card(k));
    }
    inner = inner.child(card);
    if let Some(n) = &s.notice {
        inner = inner.child(text(n.clone()).font(k.ty.small).color(k.c.text_muted).wrap());
    }
    col().w_full().padding(16.0).items_center().child(inner).key("composer")
}

// ---------------------------------------------------------------- inspector

fn project_field(k: &Kit, label: &str, value: &str) -> El {
    col()
        .gap(2.0)
        .child(text(label.to_owned()).font(k.ty.small).color(k.c.text_faint))
        .child(text(value.to_owned()).font(k.ty.ui).color(k.c.text_base).wrap())
}

fn dispatch_download(s: &mut State, chat_id: i64, path: String, dest: PathBuf) {
    match bridge::DestinationSnapshot::capture(&dest) {
        Ok(confirmed) => s.dispatch(Job::Download { chat_id, path, dest, confirmed }),
        Err(error) => {
            s.notice = Some(format!(
                "Download falhou: {error}; confirme o download novamente"
            ));
        }
    }
}

fn generated_row(s: &State, file: &FileRow, i: usize, in_chat: bool, k: &Kit) -> El {
    let name = file.name.clone();
    let suggested = file.name.clone();
    let path = file.path.clone();
    let size = file.size;
    let live = s.live.is_some();
    let chat = s.selected_chat();
    let downloading = s.downloading.iter().any(|entry| entry == &path);
    let bytes = s.download_bytes.get(&path).copied().unwrap_or(0);
    let action_key = if in_chat {
        format!("download-chat-{i}")
    } else {
        format!("download-{i}")
    };
    let row_key = if in_chat {
        format!("file-chat-{}", file.path)
    } else {
        format!("file-{}", file.path)
    };
    let action = if downloading {
        Button::new(format!("Baixando… {}", human_size(bytes)))
            .variant(ButtonVariant::Ghost)
            .disabled(true)
            .build(k)
            .key(action_key)
    } else {
        Button::new("Baixar")
            .variant(ButtonVariant::Ghost)
            .on_press(move |s: &mut State, tx: &mut Tx| {
                if !live {
                    s.notice = Some("Download no demo: sem arquivo real".into());
                    return;
                }
                let Some(chat_id) = chat else {
                    s.notice = Some("Nenhuma sessão selecionada".into());
                    return;
                };
                let path = path.clone();
                let options = FileDialogOptions {
                    title: "Salvar arquivo".into(),
                    file_name: Some(suggested.clone()),
                    ..Default::default()
                };
                tx.save_file(options, move |s: &mut State, result, _: &mut Tx| match result {
                    Ok(Some(dest)) => {
                        dispatch_download(s, chat_id, path.clone(), dest);
                    }
                    Ok(None) => {
                        // Cancelado: nenhum arquivo é criado ou alterado.
                    }
                    Err(error) => {
                        s.notice = Some(format!("Não foi possível abrir o seletor: {error}"))
                    }
                });
            })
            .build(k)
            .key(action_key)
    };
    let details = col()
        .grow(1.0)
        .min_w(0.0)
        .gap(2.0)
        .child(text(name).font(k.ty.small_medium).color(k.c.text_base).wrap())
        .child(text(human_size(size)).font(k.ty.small).color(k.c.text_faint));
    let mut entry = row()
        .key(row_key)
        .w_full()
        .gap(8.0)
        .center_y()
        .justify_between();
    entry = if in_chat {
        entry
            .padding(10.0)
            .radius(k.radius.md)
            .fill(k.c.layer_01)
            .border(1.0, k.c.border_weak)
    } else {
        entry.py(4.0)
    };
    entry.child(details).child(action)
}

/// Sends one `/cron <action> <id>` through the generic command job.
fn cron_command(s: &mut State, id: &str, action: &str) {
    if s.live.is_none() {
        if action == "review" {
            let rows = demo_cron_rows();
            let job = rows.iter().find(|job| job.id == id).cloned().unwrap_or(CronRow {
                id: id.to_owned(),
                title: String::new(),
                schedule: String::new(),
                active: true,
                next: String::new(),
                approved: false,
            });
            s.messages.push(Msg {
                user: false,
                text: String::new(),
                review: Some(demo_review_card(&job)),
            });
        } else {
            s.notice = Some(format!("cron {action} indisponível no demo"));
        }
        return;
    }
    if let Some(chat_id) = s.selected_chat() {
        s.dispatch(Job::Command { chat_id, text: format!("/cron {action} {id}") });
        s.notice = Some(format!("cron {action} {id}…"));
    }
}

/// The one fake cron row the demo inspector shows; its review exercises the card offline.
fn demo_cron_rows() -> Vec<CronRow> {
    vec![CronRow {
        id: "demo-job-1234".into(),
        title: "diário · resumo do backlog".into(),
        schedule: "diário · 09:00".into(),
        active: true,
        next: "2026-12-12T09:00:00Z".into(),
        approved: false,
    }]
}

fn demo_review_card(job: &CronRow) -> ReviewCard {
    ReviewCard {
        id: job.id.clone(),
        schedule: job.schedule.clone(),
        prompt: "Resumo do backlog: issues abertas, PRs pendentes e o que travou ontem.".into(),
        cwd: "/Users/igormaneschy/aurelia".into(),
        active: job.active,
        last_status: "ok".into(),
        next_run_at: job.next.clone(),
        approved: job.approved,
    }
}

fn cron_section(s: &State, k: &Kit) -> El {
    let demo_rows = if s.live.is_none() { demo_cron_rows() } else { Vec::new() };
    let jobs: &[CronRow] = if s.live.is_none() { &demo_rows } else { &s.cron_jobs };
    let mut list = col().w_full().gap(6.0);
    if jobs.is_empty() {
        list = list.child(
            text("Nenhum cron agendado".to_owned())
                .font(k.ty.small)
                .color(k.c.text_faint),
        );
    }
    for (i, job) in jobs.iter().enumerate() {
        let id = job.id.clone();
        let toggle_action = if job.active { "pause" } else { "resume" };
        let toggle_label = if job.active { "Pausar" } else { "Retomar" };
        let approval = if job.approved { "Aprovado" } else { "Pendente" };
        let detail = format!(
            "{} · {} · {}",
            job.schedule,
            if job.active { "ativo" } else { "pausado" },
            approval
        );
        let mut actions = row().gap(4.0);
        actions = actions.child(
            Button::new(toggle_label)
                .variant(ButtonVariant::GhostMuted)
                .control_size(ControlSize::Small)
                .on_press({
                    let id = id.clone();
                    move |s: &mut State| cron_command(s, &id, toggle_action)
                })
                .build(k)
                .key(format!("cron-{i}-toggle")),
        );
        actions = actions.child(
            Button::new("Revisar")
                .variant(ButtonVariant::GhostMuted)
                .control_size(ControlSize::Small)
                .on_press({
                    let id = id.clone();
                    move |s: &mut State| cron_command(s, &id, "review")
                })
                .build(k)
                .key(format!("cron-{i}-review")),
        );
        actions = actions.child(
            Button::new("Apagar")
                .variant(ButtonVariant::GhostMuted)
                .control_size(ControlSize::Small)
                .on_press(move |s: &mut State| cron_command(s, &id, "del"))
                .build(k)
                .key(format!("cron-{i}-delete")),
        );
        list = list.child(
            col()
                .key(format!("cron-{}", job.id))
                .w_full()
                .gap(3.0)
                .child(text(job.title.clone()).font(k.ty.small).color(k.c.text_muted).wrap())
                .child(text(detail).font(k.ty.small).color(k.c.text_faint))
                .child(actions),
        );
    }
    list = list.child(
        Button::new("Novo cron")
            .variant(ButtonVariant::GhostMuted)
            .control_size(ControlSize::Small)
            .on_press(|s: &mut State| {
                s.notice = Some(
                    "Criar cron pelo desktop ainda não está disponível no daemon (só list/review/pause/resume/del)"
                        .into(),
                )
            })
            .build(k)
            .key("cron-new"),
    );
    list
}

fn inspector(s: &State, k: &Kit) -> El {
    let (cwd, model) = match (&s.project, s.live.is_some()) {
        (Some(project), true) => (
            project.cwd.clone(),
            if project.model.is_empty() { "—".to_owned() } else { project.model.clone() },
        ),
        (_, true) => ("—".to_owned(), "—".to_owned()),
        _ => ("/Users/igormaneschy/aurelia".to_owned(), "claude-opus-4.5 (fake)".to_owned()),
    };
    // The demo had these rows as direct children of the 14-gap inspector column.
    let selected_files = s.selected_files();
    let mut files = col().w_full().gap(14.0);
    if selected_files.is_empty() {
        files = files.child(
            text("Nenhum arquivo ainda".to_owned()).font(k.ty.small).color(k.c.text_faint),
        );
    } else {
        for (i, file) in selected_files.iter().enumerate() {
            files = files.child(generated_row(s, file, i, false, k));
        }
    }
    col()
        .key("inspector")
        .w_full()
        .padding(16.0)
        .gap(14.0)
        .child(text("Detalhes".to_owned()).font(k.ty.ui_medium).color(k.c.text_base))
        .child(text("Projeto".to_owned()).font(k.ty.small_medium).color(k.c.text_muted))
        .child(project_field(k, "cwd", &cwd))
        .child(project_field(k, "modelo", &model))
        .child(project_field(k, "ambiente", "NAS · systemd user unit"))
        .child(text("Arquivos gerados".to_owned()).font(k.ty.small_medium).color(k.c.text_muted))
        .child(files)
        .child(text("Cron".to_owned()).font(k.ty.small_medium).color(k.c.text_muted))
        .child(cron_section(s, k))
}

fn toolbar(s: &State, k: &Kit) -> Toolbar {
    let title = s.sessions.iter().find(|x| x.id == s.selected).map_or("", |x| x.title.as_str());
    let mut trailing = row().gap(8.0).center_y();
    if s.is_streaming() {
        let label = s.progress.clone().unwrap_or_else(|| "Aurelia trabalhando…".to_owned());
        trailing = trailing.child(
            row()
                .gap(6.0)
                .center_y()
                .px(8.0)
                .py(4.0)
                .radius(k.radius.md)
                .fill(k.c.layer_01)
                // Sem Loader/Spinner-dot_cycle pelo mesmo motivo do status Busy acima.
                .child(text("●").font(k.ty.small).color(k.c.text_accent))
                .child(text(label).font(k.ty.small).color(k.c.text_muted)),
        );
    }
    if matches!(s.conn, Conn::Offline { .. }) {
        trailing = trailing.child(
            Button::new("Reconectar")
                .variant(ButtonVariant::GhostMuted)
                .control_size(ControlSize::Small)
                .on_press(|s: &mut State| s.reconnect())
                .build(k)
                .key("reconnect"),
        );
    }
    trailing = trailing.child(
        IconButton::new(&shell::INSPECTOR)
            .variant(IconButtonVariant::GhostMuted)
            .expanded(s.inspector.is_open())
            .label(if s.inspector.is_open() { "Esconder inspector" } else { "Mostrar inspector" })
            .on_press(|s: &mut State| s.inspector.toggle())
            .build(k)
            .key("inspector-toggle"),
    );
    Toolbar::new().title(title).trailing(trailing)
}

fn palette_dialog(s: &State, k: &Kit, layer: &mut Vec<El>) {
    if !s.palette_open {
        return;
    }
    let items = filter_palette(s, palette_items(s), &s.palette_edit.text);
    let selected = s.palette_index.min(items.len().saturating_sub(1));
    let rows = items.iter().enumerate().fold(col().w_full().gap(1.0), |c, (i, item)| {
        let item = item.clone();
        let hint = palette_item_hint(&item);
        let label = palette_item_label(s, &item);
        let mut r = row()
            .w_full()
            .px(8.0)
            .py(6.0)
            .gap(8.0)
            .center_y()
            .radius(k.radius.sm)
            .on_press(move |s: &mut State, _: &mut Tx| palette_activate(s, item.clone()))
            .child(text(label).font(k.ty.ui).color(k.c.text_base))
            .child(el().grow(1.0))
            .child(text(hint.to_owned()).font(k.ty.small).color(k.c.text_faint));
        if !items.is_empty() && i == selected {
            r = r.fill(k.c.layer_03);
        }
        c.child(r)
    });
    let field = TextInput::new(&s.palette_edit)
        .placeholder("Buscar sessões e comandos…")
        .width(None)
        .on_edit(|s: &mut State| &mut s.palette_edit)
        .build(k)
        .on_key_preview(|s: &mut State, ev: &KeyEvent, _: &mut Tx| {
            if !s.palette_open {
                return false;
            }
            let items = filter_palette(s, palette_items(s), &s.palette_edit.text);
            match ev.key {
                Key::Escape => {
                    close_palette(s);
                    true
                }
                Key::Down => {
                    s.palette_index = step_index(s.palette_index, items.len(), 1);
                    true
                }
                Key::Up => {
                    s.palette_index = step_index(s.palette_index, items.len(), -1);
                    true
                }
                Key::Enter if !ev.mods.shift => {
                    if !items.is_empty() {
                        let item = items[s.palette_index.min(items.len() - 1)].clone();
                        palette_activate(s, item);
                    }
                    true
                }
                _ => false,
            }
        })
        .key("palette-input");
    let body = col().w_full().gap(10.0).child(field).child(rows);
    Dialog::new("palette", "Buscar")
        .open(true)
        .width(560.0)
        .height(460.0)
        .body_padded(true)
        .body_scrollable(true)
        .child(body)
        .on_close(|s: &mut State| close_palette(s))
        .build(k, layer);
}

fn confirm_dialog(s: &State, k: &Kit, layer: &mut Vec<El>) {
    let Some(chat_id) = s.confirm_delete else { return };
    let title = s
        .sessions
        .iter()
        .find(|session| session.chat_id == chat_id)
        .map(|session| session.title.clone())
        .unwrap_or_default();
    let body = text(format!("A sessão “{title}” será apagada. Não dá para desfazer."))
        .font(k.ty.ui)
        .color(k.c.text_muted)
        .wrap();
    let footer = row()
        .w_full()
        .justify_end()
        .gap(8.0)
        .child(
            Button::new("Cancelar")
                .variant(ButtonVariant::GhostMuted)
                .on_press(|s: &mut State| s.confirm_delete = None)
                .build(k)
                .key("confirm-cancel"),
        )
        .child(
            Button::new("Apagar")
                .variant(ButtonVariant::Danger)
                .on_press(move |s: &mut State| delete_session(s, chat_id))
                .build(k)
                .key("confirm-delete"),
        );
    Dialog::new("confirm-delete", "Apagar sessão?")
        .open(true)
        .width(420.0)
        .fit()
        .body_padded(true)
        .child(body)
        .footer(footer)
        .on_close(|s: &mut State| s.confirm_delete = None)
        .build(k, layer);
}

fn view(s: &State, cx: &mut Cx<State>) -> El {
    let k = rune_theme_opencode::kit(cx.system_dark());
    let mut layer = Vec::new();
    let model_trigger = model_select(s, k, &mut layer);
    let main = col()
        .w_full()
        .h_full()
        .on_drop_files(|s: &mut State, files, _: &mut Tx| stage_attachments(s, files.to_vec()))
        .on_drop_hover(|s: &mut State, over, _: &mut Tx| s.drop_over = over)
        .child(tab_strip(s, k, cx.layout_size("sessions").map(|z| z[0]).or(Some(640.0))))
        .child(transcript(s, k))
        .child(composer(s, k, model_trigger));
    palette_dialog(s, k, &mut layer);
    confirm_dialog(s, k, &mut layer);
    let unread = s.sessions.iter().any(|x| x.status == Status::Unread);
    let body = SplitView::new(main)
        .sidebar(&s.sidebar, |s: &mut State| &mut s.sidebar, sidebar(s, k))
        .inspector(&s.inspector, |s: &mut State| &mut s.inspector, inspector(s, k))
        .toolbar(toolbar(s, k))
        .titlebar_inset(cx.titlebar_inset())
        .frame_inset(8.0)
        .toolbar_in_panel()
        .sidebar_padding(18.0, 10.0)
        .sidebar_toggle(
            SidebarToggle::new()
                .size(ControlSize::Large)
                .past_lights(16.0)
                .edge(18.0)
                .gap(4.0)
                .in_header()
                .unread(unread),
        )
        .pane_motion(PaneMotion::new().spring(Spring::new(0.3, 0.0)).scale_with_width(480.0, 0.15, 0.3).fade_tail(0.15))
        .sidebar_peek(
            SidebarPeek::new()
                .edge(16.0, ms(40))
                .toggle_delay(ms(80))
                .below(56.0)
                .hold(15.0, ms(100))
                .spring(Spring::new(0.18, 0.0)),
        )
        .reduced_motion(cx.is_reduced_motion())
        .build(k);
    root(body, layer)
}

fn ms(n: u64) -> std::time::Duration {
    std::time::Duration::from_millis(n)
}

fn on_key(s: &mut State, ev: &KeyEvent, tx: &mut Tx) -> bool {
    if ev.key == Key::Escape && s.confirm_delete.is_some() {
        s.confirm_delete = None;
        return true;
    }
    if shell::is_sidebar_toggle(ev) {
        s.sidebar.toggle();
        return true;
    }
    if ev.is_command('i') && ev.mods.alt {
        s.inspector.toggle();
        return true;
    }
    if ev.is_command('n') {
        new_session(s);
        return true;
    }
    if ev.is_command('k') {
        if s.palette_open {
            close_palette(s);
        } else {
            open_palette(s);
        }
        return true;
    }
    // Sidebar navigation only while no text field owns the keyboard.
    if !s.palette_open && !tx.text_focused() && matches!(ev.key, Key::Down | Key::Up) {
        if let Some(index) = s.sessions.iter().position(|session| session.id == s.selected) {
            let delta = if ev.key == Key::Down { 1 } else { -1 };
            let next = step_index(index, s.sessions.len(), delta);
            let id = s.sessions[next].id.clone();
            s.select(&id);
            return true;
        }
    }
    false
}

fn main() {
    let extra = rune::extra_args();
    if extra.iter().any(|arg| arg == "--probe") {
        probe::run();
    }
    // extra_args() filters out the tooling flags it understands, so scan the raw argv.
    let argv: Vec<String> = std::env::args().skip(1).collect();
    let live = if argv.iter().any(|arg| arg == "--demo") {
        false
    } else if argv.iter().any(|arg| arg == "--live") {
        true
    } else {
        // Daily-driver default: windowed launches are live; headless tooling stays demo.
        const HEADLESS_FLAGS: [&str; 13] = [
            "--snap", "--tree", "--script", "--video", "--html", "--strip", "--trace",
            "--list-scenes", "--list-windows", "--scene", "--theme", "--size", "--frames",
        ];
        !argv
            .iter()
            .any(|arg| HEADLESS_FLAGS.iter().any(|f| arg == f || arg.starts_with(&format!("{f}="))))
    };

    let chrome = Chrome { full_size_content: true, traffic_lights: Some((16.0, 25.0)), drag_regions: true };
    let spec = AppSpec {
        scenes: &[
            ("session", scene_session),
            ("streaming", scene_streaming),
            ("inspector", scene_inspector),
            ("palette", scene_palette),
            ("renamed", scene_renamed),
            ("cron-review", scene_cron_review),
        ],
        fonts: rune_theme_opencode::FONTS,
        families: rune_theme_opencode::FAMILIES,
        poll: Some(poll),
        on_key: Some(on_key),
        ..AppSpec::new("Aurelia", (1180.0, 780.0), init, view)
    };

    let app = App::new(spec).chrome(chrome).on_key_capture(|s: &mut State, ev: &KeyEvent, _: &mut Tx| {
        // Kit renaming only commits on the editor's own Enter; commit here too so a
        // rename typed in the sidebar lands even if focus already moved on.
        if s.renaming.is_some() && ev.key == Key::Enter {
            commit_renaming(s);
        }
        false
    });
    let handle = app.handle();

    let bridge = if live {
        let ui = handle.clone();
        Some(Bridge::spawn(move |event: UiEvent| {
            ui.update(move |state: &mut State, _: &mut Tx| {
                for job in state.apply_bridge(event) {
                    state.dispatch(job);
                }
            });
        }))
    } else {
        None
    };
    let boot = bridge.clone();
    let init_bridge = bridge;

    app.init(move || {
        let mut state = init();
        if let Some(bridge) = init_bridge {
            eprintln!("[aurelia-rune] modo live · socket={}", bridge.socket());
            state.conn = Conn::Connecting;
            // Live starts empty: the demo session list must never be clickable
            // (its sentinel chat_ids are rejected by the daemon) before load.
            state.sessions.clear();
            state.selected.clear();
            state.messages.clear();
            state.by_chat.clear();
            state.files_by_chat.clear();
            state.live = Some(bridge);
        }
        state
    })
    .on_ready(move |_| {
        if let Some(bridge) = &boot {
            eprintln!("[aurelia-rune] boot");
            bridge.send(Job::Boot);
        }
    })
    .run();
}

#[cfg(test)]
mod tests {
    use super::*;
    use bridge::HistoryRow;
    use rune::{Env, Runtime};

    const DM: i64 = -9_000_001;

    fn live_state() -> (State, tokio::sync::mpsc::UnboundedReceiver<Job>) {
        let mut s = init();
        let (bridge, jobs) = Bridge::channel_for_test();
        s.live = Some(bridge);
        s.sessions = vec![Session {
            id: format!("c{DM}"),
            chat_id: DM,
            title: "DM".into(),
            subtitle: "0 mensagens".into(),
            detail: String::new(),
            status: Status::Idle,
            unread: 0,
        }];
        s.selected = format!("c{DM}");
        s.messages.clear();
        (s, jobs)
    }

    #[test]
    fn renders_and_finishes_the_stream_across_a_queued_prompt() {
        let env = Env { system_dark: true, scale: 2.0 };
        let mut rt = Runtime::new(init(), view, (1180.0, 780.0), env);
        rt.frame(0.0);
        assert!(!rt.elements().is_empty(), "the shell draws elements");

        let mut s = init();
        start_streaming(&mut s, "primeira".to_owned());
        let chat_id = s.selected_chat().unwrap();
        s.queue.push((chat_id, "segunda".to_owned()));
        for _ in 0..100_000 {
            if !tick(&mut s) {
                break;
            }
        }
        assert!(s.streaming.is_none());
        assert!(s.queue.is_empty());
        assert_eq!(s.messages.last().map(|m| m.text.as_str()), Some(FAKE_ANSWER));
    }

    #[test]
    fn the_streaming_scene_draws_with_the_partial_answer() {
        let env = Env { system_dark: true, scale: 2.0 };
        let mut s = init();
        scene_streaming(&mut s);
        let mut rt = Runtime::new(s, view, (1180.0, 780.0), env);
        rt.frame(0.0);
        assert!(!rt.elements().is_empty());
    }

    #[test]
    fn renamed_session_title_reaches_the_tab_strip() {
        let env = Env { system_dark: true, scale: 2.0 };
        let mut rt = Runtime::new(init(), view, (1180.0, 780.0), env);
        rt.frame(0.0);
        rt.update(|s: &mut State, _: &mut Tx| {
            s.sessions[0].title = "DM principal (renomeada)".into();
        });
        rt.frame(1.0 / 60.0);
        rt.frame(2.0 / 60.0);
        // Painted text elements (not the a11y tree, which reads fresh items):
        // sidebar row + toolbar title + tab strip label. If the strip kept its
        // retained label from mount time, the count stays at 2.
        let painted = rt
            .elements()
            .iter()
            .filter(|e| e.text.as_deref().is_some_and(|t| t.contains("renomeada")))
            .count();
        assert!(
            painted >= 3,
            "new title should be painted in sidebar, toolbar and tab (got {painted})"
        );
    }

    #[test]
    fn select_commits_a_pending_rename() {
        let mut s = init();
        let first = s.sessions[0].id.clone();
        let second = s.sessions[1].id.clone();
        s.renaming = Some(first.clone());
        s.rename = TextEdit::new("Nome digitado");
        s.select(&second);
        assert!(s.renaming.is_none());
        assert_eq!(s.sessions[0].title, "Nome digitado");
    }

    #[test]
    fn dispatch_drops_demo_sentinel_chat_ids() {
        let (s, mut jobs) = live_state();
        s.dispatch(Job::Open { chat_id: -9001001 });
        assert!(jobs.try_recv().is_err(), "sentinel id must not reach the worker");
        s.dispatch(Job::Open { chat_id: DM });
        assert!(jobs.try_recv().is_ok(), "real DM id passes");
    }

    #[test]
    fn the_inspector_scene_opens_the_pane() {
        let mut s = init();
        scene_inspector(&mut s);
        assert!(s.inspector.is_open());
    }

    #[test]
    fn live_stream_events_fill_the_transcript_and_drain_the_queue() {
        let (mut s, mut jobs) = live_state();
        s.apply_bridge(UiEvent::StreamStarted { chat_id: DM, text: "ping".into() });
        s.apply_bridge(UiEvent::StreamChunk { chat_id: DM, text: "po".into() });
        s.apply_bridge(UiEvent::StreamChunk { chat_id: DM, text: "ng".into() });
        s.apply_bridge(UiEvent::StreamProgress { chat_id: DM, label: "Aguardando o modelo…".into() });
        assert_eq!(s.messages.len(), 2);
        assert_eq!(s.messages.last().map(|m| m.text.as_str()), Some("pong"));
        assert_eq!(s.progress.as_deref(), Some("Aguardando o modelo…"));

        // A short reply arrives whole and replaces the streamed text.
        s.apply_bridge(UiEvent::StreamMessage { chat_id: DM, text: "pong".into() });
        assert_eq!(s.messages.last().map(|m| m.text.as_str()), Some("pong"));

        s.queue.push((DM, "próxima".into()));
        let follow = s.apply_bridge(UiEvent::StreamDone { chat_id: DM });
        assert!(s.progress.is_none());
        assert!(s.live_run.is_none());
        assert_eq!(follow, vec![Job::Send { chat_id: DM, text: "próxima".into(), attachments: Vec::new() }]);
        for job in follow {
            s.dispatch(job);
        }
        assert_eq!(jobs.try_recv().ok(), Some(Job::Send { chat_id: DM, text: "próxima".into(), attachments: Vec::new() }));
    }

    #[test]
    fn live_history_and_failure_events_map_to_the_transcript() {
        let (mut s, _jobs) = live_state();
        s.apply_bridge(UiEvent::HistoryLoaded {
            chat_id: DM,
            rows: vec![
                HistoryRow { user: true, text: "oi".into() },
                HistoryRow { user: false, text: "olá".into() },
            ],
        });
        assert_eq!(s.messages.len(), 2);
        assert!(s.messages[0].user);
        assert!(!s.messages[1].user);

        s.apply_bridge(UiEvent::StreamStarted { chat_id: DM, text: "de novo".into() });
        let follow = s.apply_bridge(UiEvent::StreamFailed {
            chat_id: DM,
            message: "boom".into(),
            retry: "de novo".into(),
        });
        assert!(follow.is_empty());
        assert_eq!(s.last_failed.as_deref(), Some("de novo"));
        // History loaded 2 messages; StreamStarted appended the user echo and the empty bubble.
        assert_eq!(s.failed_at, Some(3));
        assert!(s.messages[3].text.contains("sem resposta"));
        assert!(s.notice.as_deref().unwrap_or_default().contains("boom"));
        assert!(s.live_run.is_none());
    }

    #[test]
    fn cancel_appends_the_marker_and_leaves_the_queue() {
        let (mut s, _jobs) = live_state();
        s.apply_bridge(UiEvent::StreamStarted { chat_id: DM, text: "para".into() });
        s.apply_bridge(UiEvent::StreamChunk { chat_id: DM, text: "meio".into() });
        s.queue.push((DM, "depois".into()));
        s.apply_bridge(UiEvent::StreamCancelled { chat_id: DM });
        let text = s.messages.last().map(|m| m.text.as_str()).unwrap_or_default();
        assert!(text.starts_with("meio"));
        assert!(text.contains("cancelada"));
        assert_eq!(s.queue.len(), 1);
        assert!(s.live_run.is_none());
    }

    #[test]
    fn dial_failure_restores_draft() {
        let (mut s, _jobs) = live_state();
        s.draft = TextEdit::new("");
        let follow = s.apply_bridge(UiEvent::StreamFailed {
            chat_id: DM,
            message: "sem conexão".into(),
            retry: "texto original".into(),
        });
        assert!(follow.is_empty());
        assert_eq!(s.draft.text, "texto original");
        assert_eq!(s.last_failed.as_deref(), Some("texto original"));
    }

    #[test]
    fn send_without_session_keeps_draft() {
        let (mut s, _jobs) = live_state();
        s.sessions.clear();
        s.selected.clear();
        s.draft = TextEdit::new("oi");
        send_draft(&mut s);
        assert_eq!(s.draft.text, "oi");
        assert_eq!(s.notice.as_deref(), Some("Nenhuma sessão selecionada"));
    }

    #[test]
    fn queue_targets_origin_chat() {
        let (mut s, _jobs) = live_state();
        let other = -9_000_002;
        s.sessions.push(Session {
            id: format!("c{other}"),
            chat_id: other,
            title: "outra".into(),
            subtitle: String::new(),
            detail: String::new(),
            status: Status::Idle,
            unread: 0,
        });
        s.apply_bridge(UiEvent::StreamStarted { chat_id: DM, text: "primeira".into() });
        s.draft = TextEdit::new("enfileirada");
        send_draft(&mut s);
        assert_eq!(s.queue, vec![(DM, "enfileirada".to_owned())]);

        // Move the selection while the turn still runs, then finish it.
        s.selected = format!("c{other}");
        s.live_run = None;
        let follow = s.drain_queue();
        assert_eq!(follow, vec![Job::Send { chat_id: DM, text: "enfileirada".into(), attachments: Vec::new() }]);
    }

    #[test]
    fn chunks_for_another_session_land_there_and_mark_it_unread() {
        let (mut s, _jobs) = live_state();
        let other = -9_000_002;
        s.sessions.push(Session {
            id: format!("c{other}"),
            chat_id: other,
            title: "outra".into(),
            subtitle: String::new(),
            detail: String::new(),
            status: Status::Idle,
            unread: 0,
        });
        s.apply_bridge(UiEvent::StreamStarted { chat_id: other, text: "ping".into() });
        s.apply_bridge(UiEvent::StreamChunk { chat_id: other, text: "po".into() });
        s.apply_bridge(UiEvent::StreamChunk { chat_id: other, text: "ng".into() });
        assert!(s.messages.is_empty(), "the selected transcript stays untouched");
        let parked = s.by_chat.get(&other).expect("transcript parked by chat");
        assert_eq!(parked.last().map(|m| m.text.as_str()), Some("pong"));
        let session = s.sessions.iter().find(|x| x.chat_id == other).unwrap();
        assert!(session.unread > 0);
        // Still running, so the busy dot wins over unread until the turn ends.
        assert_eq!(session.status, Status::Busy);

        s.apply_bridge(UiEvent::StreamDone { chat_id: other });
        assert_eq!(s.sessions.iter().find(|x| x.chat_id == other).unwrap().status, Status::Unread);

        s.select(&format!("c{other}"));
        assert_eq!(s.messages.last().map(|m| m.text.as_str()), Some("pong"));
        assert_eq!(s.sessions.iter().find(|x| x.chat_id == other).unwrap().unread, 0);
    }

    #[test]
    fn attachments_respect_count_and_size_limits() {
        let candidates: Vec<(PathBuf, u64)> = (0..12)
            .map(|i| (PathBuf::from(format!("/tmp/f{i}.txt")), 10))
            .collect();
        let (accepted, error) = fit_attachments(&[], candidates);
        assert_eq!(accepted.len(), MAX_ATTACHMENTS);
        assert_eq!(error.as_deref(), Some("Limite de 10 anexos"));

        let big = vec![(PathBuf::from("/tmp/big.bin"), MAX_ATTACHMENT_BYTES + 1)];
        let (accepted, error) = fit_attachments(&[], big);
        assert!(accepted.is_empty());
        assert!(error.unwrap_or_default().contains("25 MB"));

        let small = vec![(PathBuf::from("/tmp/ok.txt"), 1024)];
        let (accepted, error) = fit_attachments(&[], small);
        assert_eq!(accepted.len(), 1);
        assert!(error.is_none());
    }

    #[test]
    fn cron_list_payload_maps_to_rows() {
        let data = serde_json::json!({"jobs": [
            {"id": "abc", "schedule": "@daily", "prompt": "Resumo do backlog\ncom detalhes", "active": true, "next_run_at": "2026-12-12T09:00:00Z"},
            {"id": "def", "schedule": "*/5 * * * *", "prompt": "", "active": false}
        ]});
        let rows = parse_cron_list(&data);
        assert_eq!(rows.len(), 2);
        assert_eq!(rows[0].id, "abc");
        assert_eq!(rows[0].title, "Resumo do backlog");
        assert!(rows[0].active);
        assert_eq!(rows[0].next, "2026-12-12T09:00:00Z");
        assert_eq!(rows[1].schedule, "*/5 * * * *");
        assert!(!rows[1].active);
        assert_eq!(rows[1].title, "cron sem prompt");
    }

    #[test]
    fn cron_list_approval_recorded_maps_per_job() {
        let data = serde_json::json!({"jobs": [
            {"id": "approved", "schedule": "@daily", "prompt": "revisado", "active": true, "approval_recorded": true},
            {"id": "pending", "schedule": "@daily", "prompt": "novo", "active": true}
        ]});
        let rows = parse_cron_list(&data);
        assert_eq!(rows.len(), 2);
        assert!(rows[0].approved, "approval_recorded true maps to an approved row");
        assert!(!rows[1].approved, "a payload without approval_recorded is pending");
    }

    #[test]
    fn cron_review_payload_maps_to_the_card_and_keeps_the_full_id() {
        let data = serde_json::json!({"job": {
            "id": "demo-job-1234",
            "schedule": "diário · 09:00",
            "prompt": "Resumo do backlog",
            "cwd": "/Users/igormaneschy/aurelia",
            "active": true,
            "last_status": "ok",
            "next_run_at": "2026-12-12T09:00:00Z"
        }});
        let card = parse_cron_review(&data).expect("payload with a job parses");
        assert_eq!(card.id, "demo-job-1234");
        assert_eq!(card.schedule, "diário · 09:00");
        assert_eq!(card.prompt, "Resumo do backlog");
        assert_eq!(card.cwd, "/Users/igormaneschy/aurelia");
        assert!(card.active);
        assert_eq!(card.last_status, "ok");
        assert_eq!(card.next_run_at, "2026-12-12T09:00:00Z");
        assert!(!card.approved);

        let approved = serde_json::json!({"job": {"id": "abc", "approval_recorded": true}});
        let card = parse_cron_review(&approved).expect("approved payload parses");
        assert!(card.approved);
        assert_eq!(card.id, "abc");

        assert!(parse_cron_review(&serde_json::json!({"job": {}})).is_none());
        assert!(parse_cron_review(&serde_json::Value::Null).is_none());
    }

    #[test]
    fn download_progress_tracks_and_clears_the_row() {
        let (mut s, _jobs) = live_state();
        s.apply_bridge(UiEvent::DownloadProgress { path: "out.md".into(), bytes: 0 });
        s.apply_bridge(UiEvent::DownloadProgress { path: "out.md".into(), bytes: 2048 });
        assert!(s.downloading.contains(&"out.md".to_owned()));
        assert_eq!(s.download_bytes.get("out.md").copied(), Some(2048));
        s.apply_bridge(UiEvent::DownloadDone {
            path: "out.md".into(),
            dest: "/tmp/out.md".into(),
            size: 2048,
        });
        assert!(s.downloading.is_empty());
        assert!(s.download_bytes.get("out.md").is_none());
        let notice = s.notice.unwrap_or_default();
        assert!(notice.contains("/tmp/out.md"), "{notice}");
        assert!(notice.contains("2 KB"), "{notice}");
    }

    #[test]
    fn download_failure_never_shows_publish_confirmation() {
        let (mut s, _jobs) = live_state();
        s.apply_bridge(UiEvent::DownloadProgress { path: "out.md".into(), bytes: 10 });
        s.apply_bridge(UiEvent::DownloadFailed { path: "out.md".into(), message: "sequência inválida".into() });
        assert!(s.downloading.is_empty());
        assert!(s.download_bytes.get("out.md").is_none());
        let notice = s.notice.unwrap_or_default();
        assert!(notice.contains("Download falhou"), "{notice}");
        assert!(!notice.contains("Salvo em"), "{notice}");
    }

    #[cfg(unix)]
    #[test]
    fn download_destination_inspection_error_is_visible_and_not_dispatched() {
        let (mut s, mut jobs) = live_state();
        let dir = std::env::temp_dir().join(format!(
            "aurelia-rune-main-test-{}-{}",
            std::process::id(),
            std::time::SystemTime::now()
                .duration_since(std::time::UNIX_EPOCH)
                .unwrap()
                .as_nanos()
        ));
        std::fs::create_dir_all(&dir).unwrap();
        let dest = dir.join("quebrado.bin");
        std::os::unix::fs::symlink(dir.join("ausente.bin"), &dest).unwrap();
        dispatch_download(&mut s, DM, "saida.bin".into(), dest);
        let notice = s.notice.unwrap_or_default();
        assert!(notice.contains("Download falhou"), "{notice}");
        assert!(notice.contains("symlink quebrado"), "{notice}");
        assert!(jobs.try_recv().is_err(), "inspection error must not enqueue a download");
        let _ = std::fs::remove_dir_all(&dir);
    }

    #[test]
    fn download_dispatch_captures_confirmed_snapshot() {
        let (mut s, mut jobs) = live_state();
        let dir = std::env::temp_dir().join(format!(
            "aurelia-rune-main-capture-{}-{}",
            std::process::id(),
            std::time::SystemTime::now()
                .duration_since(std::time::UNIX_EPOCH)
                .unwrap()
                .as_nanos()
        ));
        std::fs::create_dir_all(&dir).unwrap();
        let dest = dir.join("saida.bin");
        std::fs::write(&dest, b"confirmado").unwrap();
        dispatch_download(&mut s, DM, "saida.bin".into(), dest.clone());
        let expected = bridge::DestinationSnapshot::capture(&dest).expect("capture snapshot");
        match jobs.try_recv().expect("download job dispatched") {
            Job::Download { dest: job_dest, confirmed, .. } => {
                assert_eq!(job_dest, dest);
                assert_eq!(confirmed, expected);
            }
            other => panic!("expected Download job, got {other:?}"),
        }
        assert!(s.notice.is_none(), "dispatch does not show a failure notice");
        let _ = std::fs::remove_dir_all(&dir);
    }

    fn add_second_chat(s: &mut State) -> (i64, String) {
        let chat_id = -9_000_002;
        let id = format!("c{chat_id}");
        s.sessions.push(Session {
            id: id.clone(),
            chat_id,
            title: "Geral".into(),
            subtitle: "0 mensagens".into(),
            detail: String::new(),
            status: Status::Idle,
            unread: 0,
        });
        (chat_id, id)
    }

    #[test]
    fn live_file_event_shows_download_card_in_conversation_even_with_inspector_closed() {
        let (mut s, _jobs) = live_state();
        assert!(!s.inspector.is_open(), "inspector starts collapsed");
        s.apply_bridge(UiEvent::StreamStarted {
            chat_id: DM,
            text: "preciso de arquivo de teste. com um texto simple para testar o download".into(),
        });
        s.apply_bridge(UiEvent::FileGenerated {
            chat_id: DM,
            file: bridge::FileEntry {
                name: "arquivo-teste.txt".into(),
                path: "/home/maneschy/Aurelia/groups/igoreaurelia/general/arquivo-teste.txt".into(),
                size: 42,
            },
        });
        s.apply_bridge(UiEvent::StreamMessage { chat_id: DM, text: "Feito.".into() });
        s.apply_bridge(UiEvent::StreamDone { chat_id: DM });

        let env = Env { system_dark: true, scale: 2.0 };
        let mut rt = Runtime::new(s, view, (1180.0, 780.0), env);
        rt.frame(0.0);
        let elements = rt.elements();
        assert!(
            elements.iter().any(|e| e.key.as_deref()
                == Some("file-chat-/home/maneschy/Aurelia/groups/igoreaurelia/general/arquivo-teste.txt")),
            "the file card is in the conversation tree"
        );
        assert!(
            elements
                .iter()
                .any(|e| e.key.as_deref() == Some("download-chat-0")),
            "the conversation card exposes its Baixar action"
        );
        assert!(
            elements
                .iter()
                .any(|e| e.text.as_deref() == Some("arquivo-teste.txt")),
            "the file name is visible in the conversation"
        );
        assert!(
            elements.iter().any(|e| e.text.as_deref() == Some("42 B")),
            "the file size is visible in the conversation"
        );
        assert!(
            elements.iter().any(|e| e.text.as_deref() == Some("Baixar")
                || e.label.as_deref() == Some("Baixar")),
            "the Baixar button is visible in the conversation"
        );
        assert!(
            rt.presented("download-chat-0").is_some(),
            "the conversation download action is presented with the inspector closed"
        );
    }

    #[test]
    fn chat_switch_and_file_list_restore_cards_without_duplicates_or_cross_chat_leaks() {
        let (mut s, _jobs) = live_state();
        let (other, other_id) = add_second_chat(&mut s);
        let path = "/home/maneschy/Aurelia/groups/igoreaurelia/general/arquivo-teste.txt".to_owned();
        let file = bridge::FileEntry {
            name: "arquivo-teste.txt".into(),
            path: path.clone(),
            size: 42,
        };
        s.apply_bridge(UiEvent::FileGenerated { chat_id: DM, file: file.clone() });
        s.apply_bridge(UiEvent::FileGenerated { chat_id: DM, file: file.clone() });
        assert_eq!(s.selected_files().len(), 1, "live events deduplicate by path");

        s.select(&other_id);
        assert!(s.selected_files().is_empty(), "another chat does not inherit DM files");
        // A delayed file_list answer for the previous chat must not touch the selected chat.
        s.apply_bridge(UiEvent::FilesLoaded {
            chat_id: DM,
            files: vec![bridge::FileEntry {
                name: "stale.txt".into(),
                path: "/tmp/stale.txt".into(),
                size: 1,
            }],
        });
        assert!(s.selected_files().is_empty(), "delayed answer from DM is ignored while on another chat");

        let dm_id = format!("c{DM}");
        s.select(&dm_id);
        assert_eq!(s.selected_files().len(), 1, "cached card survives switching back");
        assert_eq!(s.selected_files()[0].name, "arquivo-teste.txt");

        // Recovery from file_list (even with a repeated row) keeps one card.
        s.apply_bridge(UiEvent::FilesLoaded {
            chat_id: DM,
            files: vec![file.clone(), file.clone()],
        });
        assert_eq!(s.selected_files().len(), 1, "file_list rows deduplicate by path");
        assert_eq!(s.selected_files()[0].size, 42);
        // Live replay after the list also does not duplicate.
        s.apply_bridge(UiEvent::FileGenerated { chat_id: DM, file: file.clone() });
        assert_eq!(s.selected_files().len(), 1, "replayed event deduplicates against file_list");

        // Other chat gets its own list without leaking DM's row.
        let other_file = bridge::FileEntry {
            name: "outro.txt".into(),
            path: "/tmp/outro.txt".into(),
            size: 7,
        };
        s.select(&other_id);
        s.apply_bridge(UiEvent::FilesLoaded { chat_id: other, files: vec![other_file] });
        assert_eq!(s.selected_files().len(), 1);
        assert_eq!(s.selected_files()[0].name, "outro.txt");
        // A response for DM while on the other chat is ignored, and switching back keeps DM's row.
        s.apply_bridge(UiEvent::FilesLoaded {
            chat_id: DM,
            files: vec![bridge::FileEntry {
                name: "stale-dm.txt".into(),
                path: "/tmp/stale-dm.txt".into(),
                size: 9,
            }],
        });
        assert_eq!(s.selected_files()[0].name, "outro.txt");
        s.select(&dm_id);
        assert_eq!(s.selected_files().len(), 1);
        assert_eq!(s.selected_files()[0].name, "arquivo-teste.txt");
    }

    #[test]
    fn assistant_text_mentioning_a_file_does_not_invent_a_download_card() {
        let (mut s, _jobs) = live_state();
        s.apply_bridge(UiEvent::StreamStarted {
            chat_id: DM,
            text: "preciso de arquivo de teste".into(),
        });
        s.apply_bridge(UiEvent::StreamMessage {
            chat_id: DM,
            text: "arquivo-teste.txt criado em /tmp/arquivo-teste.txt".into(),
        });
        s.apply_bridge(UiEvent::StreamDone { chat_id: DM });
        assert!(s.selected_files().is_empty(), "no file without a daemon event or metadata");
        let env = Env { system_dark: true, scale: 2.0 };
        let mut rt = Runtime::new(s, view, (1180.0, 780.0), env);
        rt.frame(0.0);
        assert!(
            !rt.elements()
                .iter()
                .any(|e| e.key.as_deref().is_some_and(|key| key.starts_with("file-chat-"))),
            "assistant markdown never fabricates a file card"
        );
    }

    #[test]
    fn palette_filter_matches_sessions_and_commands_case_insensitively() {
        let s = init();
        let items = palette_items(&s);
        assert_eq!(filter_palette(&s, items.clone(), "").len(), items.len());
        assert_eq!(filter_palette(&s, items.clone(), "   ").len(), items.len());

        let hits = filter_palette(&s, items.clone(), "HOTFIX");
        assert!(
            hits.iter()
                .any(|item| matches!(item, PaletteItem::Session(chat) if *chat == -9_001_001)),
            "the session title matches by substring, ignoring case"
        );

        let commands = filter_palette(&s, items, "/usage");
        assert_eq!(commands, vec![PaletteItem::Command("/usage")]);
    }

    #[test]
    fn slash_menu_filters_by_prefix_and_accept_sets_the_draft() {
        let models = [ModelEntry { provider: "anthropic".into(), id: "claude-opus-4.5".into() }];
        assert!(slash_hits("/he", &models).iter().any(|h| h.label == "/help"));
        assert!(slash_hits("/help ", &models).is_empty(), "no second level for /help");
        assert!(slash_hits("texto", &models).is_empty());
        assert!(slash_hits("/zzz", &models).is_empty());
        // Second level: subcommands and model ids after the space.
        assert!(slash_hits("/cron pa", &models).iter().any(|h| h.label == "/cron pause <id>"));
        assert_eq!(slash_hits("/cron ", &models).len(), 5);
        let model_hits = slash_hits("/model cl", &models);
        assert_eq!(model_hits.len(), 1);
        assert_eq!(model_hits[0].draft, "/model claude-opus-4.5");

        let mut s = init();
        s.draft = TextEdit::new("/mo");
        assert!(slash_open(&s));
        s.slash_index = 1;
        let hit = slash_hits("/mo", &s.models)
            .into_iter()
            .find(|h| h.label == "/model")
            .expect("/model is a completion for /mo");
        accept_slash_hit(&mut s, &hit);
        assert_eq!(s.draft.text, "/model ");
        assert!(s.draft.focused);
        assert!(slash_open(&s), "after /model the menu now offers model ids");

        s.draft = TextEdit::new("/he");
        s.slash_dismissed_for = s.draft.text.len();
        assert!(!slash_open(&s), "Esc keeps the menu hidden for that exact draft");
    }

    #[test]
    fn prompt_history_steps_and_restores_the_stash() {
        let mut s = init();
        s.messages = vec![
            Msg { user: true, text: "primeira".into(), review: None },
            Msg { user: false, text: "ok".into(), review: None },
            Msg { user: true, text: "segunda".into(), review: None },
        ];
        s.draft = TextEdit::new("rascunho");
        assert!(history_step(&mut s, -1));
        assert_eq!(s.draft.text, "segunda");
        assert!(history_step(&mut s, -1));
        assert_eq!(s.draft.text, "primeira");
        assert!(history_step(&mut s, 1));
        assert_eq!(s.draft.text, "segunda");
        assert!(history_step(&mut s, 1));
        assert_eq!(s.draft.text, "rascunho", "down past newest restores the stash");
        assert!(!history_step(&mut s, 1), "down with no browsing falls through to the editor");
    }

    #[test]
    fn transcript_markdown_text_can_be_selected_by_dragging() {
        let env = Env { system_dark: true, scale: 2.0 };
        let mut rt = Runtime::new(init(), view, (1180.0, 780.0), env);
        rt.frame(0.0);
        let rect = rt.presented("md-1").expect("assistant markdown is presented").0;
        let (x, y, w, h) = (rect[0], rect[1], rect[2], rect[3]);
        rt.pointer_down(x + 2.0, y + h / 2.0);
        rt.pointer_move(x + w - 2.0, y + h / 2.0);
        rt.pointer_up(x + w - 2.0, y + h / 2.0);
        rt.frame(1.0 / 60.0);
        assert!(
            rt.elements().iter().any(|e| e.selected.as_deref().is_some_and(|t| !t.is_empty())),
            "dragging across the markdown should select some of its text"
        );
    }

    #[test]
    fn step_index_clamps_at_both_ends() {
        assert_eq!(step_index(0, 3, -1), 0);
        assert_eq!(step_index(0, 3, 1), 1);
        assert_eq!(step_index(2, 3, 1), 2);
        assert_eq!(step_index(9, 3, 1), 2);
        assert_eq!(step_index(0, 0, 1), 0);
    }

    #[test]
    fn loading_history_blocks_send_and_keeps_the_draft() {
        let (mut s, mut jobs) = live_state();
        s.loading_chat = Some(DM);
        s.draft = TextEdit::new("oi");
        send_draft(&mut s);
        assert_eq!(s.draft.text, "oi");
        assert_eq!(s.notice.as_deref(), Some("Carregando histórico…"));
        assert!(jobs.try_recv().ok().is_none(), "nothing reaches the worker");

        s.apply_bridge(UiEvent::HistoryLoaded { chat_id: DM, rows: Vec::new() });
        assert!(s.loading_chat.is_none());
        assert!(s.draft.focused);
    }
}