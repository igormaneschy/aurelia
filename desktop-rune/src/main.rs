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

use bridge::{Bridge, Job, SessionRow, UiEvent};
use rune::{
    App, AppSpec, Chrome, Cx, El, Icon, Key, KeyEvent, ScrollSpec, Spring, TextEdit, Tx, col, el, row, text,
};
use rune_kit::shell::{
    self, PaneMotion, PaneState, RowStatus, Sidebar, SidebarPeek, SidebarRow, SidebarSection, SidebarToggle,
    SplitView, TabDragState, TabItem, TabItemStatus, TabOrientation, TabReorder, TabStrip, Toolbar,
};
use rune_kit::{
    Button, ButtonVariant, ControlSize, IconButton, IconButtonVariant, Kit, Loader, Markdown, TextArea,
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

#[derive(Clone, Copy, PartialEq)]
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
}

struct StreamState {
    full: String,
    shown: usize,
    /// Index in `messages` of the assistant message being revealed.
    msg: usize,
}

struct State {
    sidebar: PaneState,
    inspector: PaneState,
    sessions: Vec<Session>,
    selected: String,
    renaming: Option<String>,
    rename: TextEdit,
    messages: Vec<Msg>,
    draft: TextEdit,
    /// Pending prompts while a run is in flight: originating chat id plus text.
    queue: Vec<(i64, String)>,
    streaming: Option<StreamState>,
    notice: Option<String>,
    tab_drag: TabDragState,
    next_id: usize,
    /// Present only with `--live`: job queue to the IPC worker.
    live: Option<Bridge>,
    conn: Conn,
    project: Option<Project>,
    files: Vec<String>,
    /// The live assistant turn in flight, if any.
    live_run: Option<LiveRun>,
    /// Run pill label from progress events.
    progress: Option<String>,
    /// `messages` index of the assistant bubble that failed.
    failed_at: Option<usize>,
    /// Text to resend from the "Tentar de novo" button.
    last_failed: Option<String>,
}

fn init() -> State {
    let s = |id: &str, chat_id: i64, title: &str, subtitle: &str, detail: &str, status| Session {
        id: id.into(),
        chat_id,
        title: title.into(),
        subtitle: subtitle.into(),
        detail: detail.into(),
        status,
    };
    let sessions = vec![
        s("s1", -9_001_000, "DM principal", "~/aurelia", "agora", Status::Unread),
        s("s2", -9_001_001, "aurelia — hotfix ipc", "aurelia/ipc", "há 2 h", Status::Busy),
        s("s3", -9_001_002, "revisão do backlog", "aurelia", "ontem", Status::Idle),
        s("s4", -9_001_003, "ideias desktop", "~/ideias", "há 3 d", Status::Unread),
    ];
    State {
        sidebar: PaneState::new(276.0).range(136.0, 640.0),
        inspector: PaneState::new(300.0).range(240.0, 460.0).collapsed(),
        selected: sessions[0].id.clone(),
        sessions,
        renaming: None,
        rename: TextEdit::new(""),
        messages: vec![
            Msg { user: true, text: "Revisa o hotfix do IPC e me diz o que falta para fechar.".into() },
            Msg { user: false, text: FAKE_ANSWER.to_owned() },
        ],
        draft: TextEdit::new(""),
        queue: Vec::new(),
        streaming: None,
        notice: None,
        tab_drag: TabDragState::new(),
        next_id: 4,
        live: None,
        conn: Conn::Demo,
        project: None,
        files: vec!["patch-ipc.diff".into(), "relatorio-hotfix.md".into()],
        live_run: None,
        progress: None,
        failed_at: None,
        last_failed: None,
    }
}

impl State {
    fn dispatch(&self, job: Job) {
        if let Some(bridge) = &self.live {
            bridge.send(job);
        }
    }

    fn selected_chat(&self) -> Option<i64> {
        self.sessions
            .iter()
            .find(|session| session.id == self.selected)
            .map(|session| session.chat_id)
    }

    fn is_streaming(&self) -> bool {
        self.streaming.is_some() || self.live_run.is_some()
    }

    /// Selecting a session: live reloads history/project/files for that chat.
    fn select(&mut self, id: &str) {
        if self.selected == id {
            return;
        }
        self.selected = id.to_owned();
        self.messages.clear();
        self.live_run = None;
        self.progress = None;
        self.failed_at = None;
        self.last_failed = None;
        if self.live.is_some()
            && let Some(chat_id) = self.selected_chat()
        {
            self.dispatch(Job::Open { chat_id });
            self.dispatch(Job::ProjectState { chat_id });
            self.dispatch(Job::FileList { chat_id });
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
                return vec![Job::Send { chat_id, text }];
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
                if self.selected_chat() != Some(chat_id) || self.live_run.is_some() {
                    return follow;
                }
                self.messages = rows
                    .into_iter()
                    .map(|row| Msg { user: row.user, text: row.text })
                    .collect();
                self.failed_at = None;
                self.last_failed = None;
            }
            UiEvent::StreamStarted { chat_id, text } => {
                if self.selected_chat() != Some(chat_id) {
                    return follow;
                }
                self.messages.push(Msg { user: true, text });
                self.messages.push(Msg { user: false, text: String::new() });
                let msg = self.messages.len() - 1;
                self.live_run = Some(LiveRun { chat_id, msg });
                self.progress = Some("Aurelia trabalhando…".to_owned());
                self.failed_at = None;
                self.last_failed = None;
            }
            UiEvent::StreamChunk { text } => {
                let Some(msg) = self.live_run.as_ref().map(|run| run.msg) else {
                    return follow;
                };
                if let Some(message) = self.messages.get_mut(msg) {
                    message.text.push_str(&text);
                }
            }
            UiEvent::StreamMessage { text } => {
                let Some(msg) = self.live_run.as_ref().map(|run| run.msg) else {
                    return follow;
                };
                if let Some(message) = self.messages.get_mut(msg) {
                    message.text = text;
                }
            }
            UiEvent::StreamProgress { label } => {
                if self.live_run.is_some() {
                    self.progress = Some(label);
                }
            }
            UiEvent::StreamDone { chat_id } => {
                if self.live_run.as_ref().map(|run| run.chat_id) != Some(chat_id) {
                    return follow;
                }
                self.live_run = None;
                self.progress = None;
                follow.extend(self.drain_queue());
            }
            UiEvent::StreamCancelled { chat_id } => {
                if self.live_run.as_ref().map(|run| run.chat_id) != Some(chat_id) {
                    return follow;
                }
                if let Some(LiveRun { msg, .. }) = self.live_run.take()
                    && let Some(message) = self.messages.get_mut(msg)
                {
                    if message.text.is_empty() {
                        message.text = "(cancelada)".to_owned();
                    } else {
                        message.text.push_str("\n\n_(cancelada)_");
                    }
                }
                self.progress = None;
                self.notice = Some(if self.queue.is_empty() {
                    "Resposta cancelada".to_owned()
                } else {
                    format!("Resposta cancelada · {} na fila", self.queue.len())
                });
            }
            UiEvent::StreamFailed { chat_id, message, retry } => {
                if self.live_run.as_ref().map(|run| run.chat_id) == Some(chat_id) {
                    let run = self.live_run.take();
                    self.progress = None;
                    if let Some(run) = run {
                        if self.messages.get(run.msg).is_some_and(|msg| msg.text.is_empty())
                            && let Some(msg) = self.messages.get_mut(run.msg)
                        {
                            msg.text = "_(sem resposta)_".to_owned();
                        }
                        self.failed_at = Some(run.msg);
                    }
                    self.last_failed = Some(retry);
                    self.notice = Some(format!("Falhou: {message}"));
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
            UiEvent::FilesLoaded { names } => {
                self.files = names;
            }
            UiEvent::Failed { message } => {
                self.notice = Some(message);
            }
        }
        follow
    }
}

fn scene_session(_: &mut State) {}

fn scene_streaming(s: &mut State) {
    s.messages = vec![
        Msg { user: true, text: "Revisa o hotfix do IPC e resume o que falta para fechar.".into() },
        Msg { user: false, text: String::new() },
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

fn start_streaming(s: &mut State, user_text: String) {
    s.messages.push(Msg { user: true, text: user_text });
    s.messages.push(Msg { user: false, text: String::new() });
    let msg = s.messages.len() - 1;
    s.streaming = Some(StreamState { full: FAKE_ANSWER.to_owned(), shown: 0, msg });
}

/// The one send path: the composer's Enter and the card's Enviar button both land here.
fn send_draft(s: &mut State) {
    let text = s.draft.text.trim().to_owned();
    if text.is_empty() {
        s.notice = Some("Digite uma mensagem".into());
        return;
    }
    if s.live.is_some() {
        if s.live_run.is_some() {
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
        s.draft = TextEdit::new("");
        s.draft.focused = true;
        s.notice = None;
        s.failed_at = None;
        s.last_failed = None;
        s.dispatch(Job::Send { chat_id, text });
        return;
    }
    if s.streaming.is_some() {
        let chat_id = s.selected_chat().unwrap_or(-9_001_000);
        s.queue.push((chat_id, text));
        s.draft = TextEdit::new("");
        s.draft.focused = true;
        s.notice = Some("Na fila".into());
        return;
    }
    s.draft = TextEdit::new("");
    s.draft.focused = true;
    s.notice = None;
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
        s.notice = Some("Criar sessão chega no P1.2".into());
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
    });
    s.selected = id;
    s.notice = Some("Nova sessão criada".into());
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
                if s.live.is_some() {
                    s.notice = Some("Fechar sessão chega no P1.2".into());
                    return;
                }
                s.sessions.retain(|x| x.id != id)
            }
        })
        .on_double_click({
            let id = id.clone();
            move |s: &mut State, _| {
                if s.live.is_some() {
                    s.notice = Some("Renomear sessão chega no P1.2".into());
                    return;
                }
                let title = s.sessions.iter().find(|x| x.id == id).map(|x| x.title.clone()).unwrap_or_default();
                s.rename = TextEdit::new(title);
                s.rename.anchor = 0;
                s.rename.focused = true;
                s.renaming = Some(id.clone());
            }
        });
    match session.status {
        Status::Busy => r = r.status(RowStatus::Busy),
        Status::Unread => r = r.status(RowStatus::Unread),
        Status::Idle => {}
    }
    if s.renaming.as_deref() == Some(session.id.as_str()) {
        r = r.renaming(
            &s.rename,
            |s: &mut State| &mut s.rename,
            |s: &mut State, _| {
                let (id, title) = (s.renaming.take(), s.rename.text.trim().to_owned());
                if let Some(x) = s.sessions.iter_mut().find(|x| Some(&x.id) == id.as_ref()).filter(|_| !title.is_empty()) {
                    x.title = title;
                }
            },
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
    if s.live.is_some() {
        s.notice = Some("Fechar sessão chega no P1.2".into());
        return;
    }
    if s.sessions.len() <= 1 {
        return;
    }
    let Some(i) = s.sessions.iter().position(|x| x.id == id) else { return };
    s.sessions.remove(i);
    if s.selected == id {
        s.selected = s.sessions[i.min(s.sessions.len() - 1)].id.clone();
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
    let strip = TabStrip::new("sessions", TabOrientation::Horizontal)
        .tabs(items)
        .active(Some(s.selected.as_str()))
        .viewport_width(width)
        .drag_state(&s.tab_drag, |s: &mut State| &mut s.tab_drag)
        .close_icon(&rune_theme_opencode::icons::XMARK_SMALL)
        .on_select(tab_select)
        .on_close(tab_close)
        .on_reorder(tab_reorder)
        .build(k);
    row().w_full().px(12.0).py(8.0).h(40.0).center_y().child(strip)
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
        .child(text(m.text.clone()).font(k.ty.body).color(k.c.text_base).wrap())
}

fn assistant_block(m: &Msg, i: usize, k: &Kit) -> El {
    Markdown::new(m.text.clone()).on_link(open_link).build(k).key(format!("md-{i}"))
}

fn copy_button(text: String, k: &Kit) -> El {
    IconButton::new(k.glyph.copy)
        .variant(IconButtonVariant::GhostMuted)
        .label("Copiar resposta")
        .on_press(move |s: &mut State, tx: &mut Tx| {
            tx.copy(text.clone());
            s.notice = Some("Copiado".into());
        })
        .build(k)
        .key("copy-answer")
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

fn message_block(m: &Msg, i: usize, last_assistant: Option<usize>, retry: bool, k: &Kit) -> El {
    let mut block = col()
        .w_full()
        .gap(6.0)
        .child(message_label(if m.user { "Você" } else { "Aurelia" }, k));
    if m.user {
        block = block.child(user_block(m, k));
    } else {
        block = block.child(assistant_block(m, i, k));
        if Some(i) == last_assistant && !m.text.is_empty() {
            block = block.child(row().w_full().child(copy_button(m.text.clone(), k)));
        }
        if retry {
            block = block.child(retry_row(k));
        }
    }
    block
}

fn transcript(s: &State, k: &Kit) -> El {
    let last_assistant = s.messages.iter().rposition(|m| !m.user);
    let column = s.messages.iter().enumerate().fold(
        col().w_full().max_w(COLUMN).min_w(0.0).gap(18.0),
        |c, (i, m)| c.child(message_block(m, i, last_assistant, s.failed_at == Some(i), k)),
    );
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
    s.queue.iter().fold(col().w_full().gap(2.0), |c, (_, q)| {
        c.child(text(format!("Na fila: {q}")).font(k.ty.small).color(k.c.text_muted).wrap())
    })
}

// ---------------------------------------------------------------- composer

fn composer(s: &State, k: &Kit) -> El {
    let field = TextArea::new(&s.draft)
        .auto_grow(1, 5)
        .plain()
        .width(None)
        .placeholder("Mensagem para a Aurelia… (Enter envia · Shift+Enter quebra linha)")
        .on_edit(|s: &mut State| &mut s.draft)
        .on_key_preview(|s: &mut State, ev: &KeyEvent, _: &mut Tx| {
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
        .on_press(|s: &mut State| s.notice = Some("Anexos por bytes chegam no P1.2".into()))
        .build(k)
        .key("attach");
    let model = Button::new(if s.live.is_some() { "modelo · daemon" } else { "modelo · fake" })
        .variant(ButtonVariant::Ghost)
        .on_press(|s: &mut State| s.notice = Some("Trocar de modelo chega no P1.2".into()))
        .build(k)
        .key("model");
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
        .child(model)
        .child(el().grow(1.0))
        .child(submit);
    let card = col()
        .w_full()
        .padding(10.0)
        .gap(8.0)
        .radius(k.radius.lg)
        .fill(k.c.layer_01)
        .border(1.0, k.c.border_base)
        .child(field)
        .child(actions);
    let mut inner = col().w_full().max_w(COLUMN).min_w(0.0).gap(8.0);
    if !s.queue.is_empty() {
        inner = inner.child(queue_strip(s, k));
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

fn generated_row(name: &str, k: &Kit) -> El {
    row()
        .w_full()
        .py(4.0)
        .gap(8.0)
        .center_y()
        .justify_between()
        .child(text(name.to_owned()).font(k.ty.small).color(k.c.text_muted))
        .child(
            Button::new("Baixar")
                .variant(ButtonVariant::Ghost)
                .on_press(|s: &mut State| s.notice = Some("Download chega no P1.2".into()))
                .build(k),
        )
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
    let mut files = col().w_full().gap(14.0);
    if s.files.is_empty() {
        files = files.child(
            text("Nenhum arquivo ainda".to_owned()).font(k.ty.small).color(k.c.text_faint),
        );
    } else {
        for name in &s.files {
            files = files.child(generated_row(name, k));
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
        .child(text("diário · 09:00 · resumo do backlog".to_owned()).font(k.ty.small).color(k.c.text_muted))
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
                .child(Loader::new().size(12.0).build(k))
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

fn view(s: &State, cx: &mut Cx<State>) -> El {
    let k = rune_theme_opencode::kit(cx.system_dark());
    let main = col()
        .w_full()
        .h_full()
        .child(tab_strip(s, k, cx.layout_size("sessions").map(|z| z[0]).or(Some(640.0))))
        .child(transcript(s, k))
        .child(composer(s, k));
    let unread = s.sessions.iter().any(|x| x.status == Status::Unread);
    SplitView::new(main)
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
        .build(k)
}

fn ms(n: u64) -> std::time::Duration {
    std::time::Duration::from_millis(n)
}

fn on_key(s: &mut State, ev: &KeyEvent, _: &mut Tx) -> bool {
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
        s.notice = Some("⌘K: palette no P2".into());
        return true;
    }
    false
}

fn main() {
    let extra = rune::extra_args();
    if extra.iter().any(|arg| arg == "--probe") {
        probe::run();
    }
    let live = extra.iter().any(|arg| arg == "--live");

    let chrome = Chrome { full_size_content: true, traffic_lights: Some((16.0, 25.0)), drag_regions: true };
    let spec = AppSpec {
        scenes: &[("session", scene_session), ("streaming", scene_streaming), ("inspector", scene_inspector)],
        fonts: rune_theme_opencode::FONTS,
        families: rune_theme_opencode::FAMILIES,
        poll: Some(poll),
        on_key: Some(on_key),
        ..AppSpec::new("Aurelia", (1180.0, 780.0), init, view)
    };

    let app = App::new(spec).chrome(chrome);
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
    fn the_inspector_scene_opens_the_pane() {
        let mut s = init();
        scene_inspector(&mut s);
        assert!(s.inspector.is_open());
    }

    #[test]
    fn live_stream_events_fill_the_transcript_and_drain_the_queue() {
        let (mut s, mut jobs) = live_state();
        s.apply_bridge(UiEvent::StreamStarted { chat_id: DM, text: "ping".into() });
        s.apply_bridge(UiEvent::StreamChunk { text: "po".into() });
        s.apply_bridge(UiEvent::StreamChunk { text: "ng".into() });
        s.apply_bridge(UiEvent::StreamProgress { label: "Aguardando o modelo…".into() });
        assert_eq!(s.messages.len(), 2);
        assert_eq!(s.messages.last().map(|m| m.text.as_str()), Some("pong"));
        assert_eq!(s.progress.as_deref(), Some("Aguardando o modelo…"));

        // A short reply arrives whole and replaces the streamed text.
        s.apply_bridge(UiEvent::StreamMessage { text: "pong".into() });
        assert_eq!(s.messages.last().map(|m| m.text.as_str()), Some("pong"));

        s.queue.push((DM, "próxima".into()));
        let follow = s.apply_bridge(UiEvent::StreamDone { chat_id: DM });
        assert!(s.progress.is_none());
        assert!(s.live_run.is_none());
        assert_eq!(follow, vec![Job::Send { chat_id: DM, text: "próxima".into() }]);
        for job in follow {
            s.dispatch(job);
        }
        assert_eq!(jobs.try_recv().ok(), Some(Job::Send { chat_id: DM, text: "próxima".into() }));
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
        s.apply_bridge(UiEvent::StreamChunk { text: "meio".into() });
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
        });
        s.apply_bridge(UiEvent::StreamStarted { chat_id: DM, text: "primeira".into() });
        s.draft = TextEdit::new("enfileirada");
        send_draft(&mut s);
        assert_eq!(s.queue, vec![(DM, "enfileirada".to_owned())]);

        // Move the selection while the turn still runs, then finish it.
        s.selected = format!("c{other}");
        s.live_run = None;
        let follow = s.drain_queue();
        assert_eq!(follow, vec![Job::Send { chat_id: DM, text: "enfileirada".into() }]);
    }
}