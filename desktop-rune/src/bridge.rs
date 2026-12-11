//! Live bridge to the Aurelia daemon over `aurelia-ipc`.
//!
//! One OS thread ("aurelia-ipc") owns a `current_thread` tokio runtime and a single
//! `mpsc` job queue. The UI never awaits IPC: it posts a [`Job`] and gets [`UiEvent`]s
//! back through `AppHandle::update`, applied by pure `State` methods.
//!
//! Stream chunks are coalesced in the worker and flushed every `CHUNK_FLUSH_MS` (or at
//! the end of the turn), so a fast model does not rebuild the transcript per token.

use std::collections::VecDeque;
use std::time::Duration;

use aurelia_ipc::{
    GeneratedFile, HistoryMessage, IpcClient, IpcError, IpcEvent, IpcMessage, ProgressPayload,
    ProjectStatePayload, RunInfo, SessionInfo, EVENT_ACK, EVENT_ERROR, EVENT_FILE_LIST,
    EVENT_HISTORY, EVENT_MESSAGE, EVENT_PROGRESS, EVENT_PROJECT_STATE, EVENT_RUN_LIST,
    EVENT_RUN_STATE, EVENT_SESSIONS, EVENT_STREAM_CHUNK, EVENT_STREAM_END,
};
use serde::de::DeserializeOwned;
use tokio::sync::mpsc::{self, UnboundedReceiver, UnboundedSender};

/// Coalescing window for `stream_chunk` events (the Tauri client uses 40 ms).
pub const CHUNK_FLUSH_MS: u64 = 50;

/// Upper bound for a single request/response exchange with the daemon.
const REQUEST_TIMEOUT: Duration = Duration::from_secs(20);

/// Shortest useful form of an error, for the footer and notices.
pub fn short_error(message: &str) -> String {
    let one_line = message.split_whitespace().collect::<Vec<_>>().join(" ");
    if one_line.chars().count() > 120 {
        let head: String = one_line.chars().take(117).collect();
        format!("{head}...")
    } else {
        one_line
    }
}

/// One row of the sidebar, already mapped from the daemon's `SessionInfo`.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct SessionRow {
    pub chat_id: i64,
    pub title: String,
    pub subtitle: String,
    pub busy: bool,
}

/// One text message from the daemon's history.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct HistoryRow {
    pub user: bool,
    pub text: String,
}

/// Work the UI hands to the worker thread.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Job {
    Boot,
    Open { chat_id: i64 },
    Send { chat_id: i64, text: String },
    Cancel { chat_id: i64 },
    ProjectState { chat_id: i64 },
    FileList { chat_id: i64 },
}

/// State changes the worker hands back to the UI thread.
#[derive(Clone, Debug, PartialEq)]
pub enum UiEvent {
    Conn {
        online: bool,
        socket: String,
        nas: bool,
        latency_ms: Option<u64>,
        error: Option<String>,
    },
    SessionsLoaded(Vec<SessionRow>),
    HistoryLoaded { chat_id: i64, rows: Vec<HistoryRow> },
    StreamStarted { chat_id: i64, text: String },
    StreamChunk { text: String },
    /// Full (non-streamed) reply; replaces whatever was streamed so far.
    StreamMessage { text: String },
    StreamProgress { label: String },
    StreamDone { chat_id: i64 },
    StreamCancelled { chat_id: i64 },
    StreamFailed { chat_id: i64, message: String, retry: String },
    ProjectLoaded { cwd: String, model: String },
    FilesLoaded { names: Vec<String> },
    Failed { message: String },
}

/// Handle held by the UI state: a job queue plus the resolved socket for display.
#[derive(Clone)]
pub struct Bridge {
    jobs: UnboundedSender<Job>,
    socket: String,
}

impl Bridge {
    /// Starts the worker thread. `post` runs on the UI thread for every [`UiEvent`].
    pub fn spawn(post: impl Fn(UiEvent) + Send + Clone + 'static) -> Bridge {
        let (jobs, queue) = mpsc::unbounded_channel();
        let resolved = IpcClient::default_path();
        let socket = match &resolved {
            Ok(path) => path.display().to_string(),
            Err(_) => "(socket não resolvido)".to_owned(),
        };
        let client = resolved.map(IpcClient::new);
        let socket_for_thread = socket.clone();
        let post_for_error = post.clone();
        let post_for_spawn = post.clone();
        let socket_for_spawn = socket.clone();
        let spawned = std::thread::Builder::new()
            .name("aurelia-ipc".to_owned())
            .spawn(move || {
                let runtime = match tokio::runtime::Builder::new_current_thread()
                    .enable_all()
                    .build()
                {
                    Ok(runtime) => runtime,
                    Err(error) => {
                        post_for_error(UiEvent::Failed {
                            message: short_error(&format!("runtime tokio: {error}")),
                        });
                        return;
                    }
                };
                let socket_for_panic = socket_for_thread.clone();
                let nas = client.as_ref().map(IpcClient::uses_nas_socket).unwrap_or(false);
                match client {
                    Ok(client) => {
                        // A panic in the worker must surface as "Reconectar", not a dead UI.
                        let outcome = std::panic::catch_unwind(std::panic::AssertUnwindSafe(move || {
                            runtime.block_on(Worker::new(client, socket_for_thread, post).run(queue))
                        }));
                        if outcome.is_err() {
                            let message = "worker de IPC caiu — Reconectar".to_owned();
                            post_for_error(UiEvent::Failed { message: message.clone() });
                            post_for_error(UiEvent::Conn {
                                online: false,
                                socket: socket_for_panic,
                                nas,
                                latency_ms: None,
                                error: Some(message),
                            });
                        }
                    }
                    Err(error) => {
                        // Socket resolution failed: footer must flip to offline too.
                        let message = short_error(&error.to_string());
                        post_for_error(UiEvent::Failed { message: message.clone() });
                        post_for_error(UiEvent::Conn {
                            online: false,
                            socket: socket_for_panic,
                            nas,
                            latency_ms: None,
                            error: Some(message),
                        });
                    }
                }
            });
        if let Err(error) = spawned {
            eprintln!("[aurelia-rune] falha ao criar a thread do IPC: {error}");
            let message = short_error(&format!("falha ao criar a thread do IPC: {error}"));
            post_for_spawn(UiEvent::Failed { message: message.clone() });
            post_for_spawn(UiEvent::Conn {
                online: false,
                socket: socket_for_spawn,
                nas: false,
                latency_ms: None,
                error: Some(message),
            });
        }
        Bridge { jobs, socket }
    }

    pub fn send(&self, job: Job) {
        if self.jobs.send(job).is_err() {
            eprintln!("[aurelia-rune] worker de IPC indisponível; job descartado");
        }
    }

    pub fn socket(&self) -> &str {
        &self.socket
    }

    /// A channel-backed bridge for tests: returns the handle and its job receiver.
    #[cfg(test)]
    pub fn channel_for_test() -> (Bridge, UnboundedReceiver<Job>) {
        let (jobs, queue) = mpsc::unbounded_channel();
        (Bridge { jobs, socket: "(teste)".to_owned() }, queue)
    }
}

/// User id sent to the daemon: 0 asks it to resolve the canonical persona.
fn user_id() -> i64 {
    std::env::var("AURELIA_IPC_USER_ID")
        .ok()
        .and_then(|raw| raw.trim().parse::<i64>().ok())
        .unwrap_or(0)
}

fn is_connection_error(error: &IpcError) -> bool {
    matches!(
        error,
        IpcError::Connect { .. } | IpcError::NoHome | IpcError::Io(_)
    )
}

fn parse_event<T: DeserializeOwned>(events: &[IpcEvent], kind: &str) -> Result<T, String> {
    let event = events
        .iter()
        .find(|event| {
            event.msg_type == kind
        })
        .ok_or_else(|| format!("o daemon não retornou o evento {kind}"))?;
    serde_json::from_str(&event.body)
        .map_err(|error| format!("resposta {kind} inválida: {error}"))
}

/// Portuguese label for the run pill, mirroring the Tauri client's mapping.
pub fn progress_label(progress: &ProgressPayload) -> String {
    if progress.tool_done {
        return "Ferramenta concluída".to_owned();
    }
    if !progress.tool_name.is_empty() {
        return if progress.detail.is_empty() {
            progress.tool_name.clone()
        } else {
            format!("{} · {}", progress.tool_name, progress.detail)
        };
    }
    let seconds = (progress.elapsed_ms / 1000).max(0);
    match progress.state.as_str() {
        "working" => "Aurelia trabalhando…".to_owned(),
        "waiting" => "Aguardando o modelo…".to_owned(),
        "stall_warning" => format!("Sem resposta há {seconds}s…"),
        "stall_urgent" => format!("Ainda aguardando há {seconds}s…"),
        "done" => "Concluído".to_owned(),
        "canceled" | "cancelled" => "Cancelado".to_owned(),
        "failed" => "Falhou".to_owned(),
        _ if !progress.detail.is_empty() => progress.detail.clone(),
        _ => "Aurelia trabalhando…".to_owned(),
    }
}

struct Worker<P: Fn(UiEvent)> {
    client: IpcClient,
    socket: String,
    post: P,
    sequence: u64,
    deferred: VecDeque<Job>,
}

impl<P: Fn(UiEvent)> Worker<P> {
    fn new(client: IpcClient, socket: String, post: P) -> Self {
        Self {
            client,
            socket,
            post,
            sequence: 0,
            deferred: VecDeque::new(),
        }
    }

    fn emit(&self, event: UiEvent) {
        (self.post)(event);
    }

    fn next_request_id(&mut self) -> String {
        self.sequence += 1;
        format!("rune-{}-{}", std::process::id(), self.sequence)
    }

    /// Conn event for a successful dial.
    fn online(&self, latency_ms: Option<u64>) -> UiEvent {
        UiEvent::Conn {
            online: true,
            socket: self.socket.clone(),
            nas: self.client.uses_nas_socket(),
            latency_ms,
            error: None,
        }
    }

    fn offline(&self, error: String) -> UiEvent {
        UiEvent::Conn {
            online: false,
            socket: self.socket.clone(),
            nas: self.client.uses_nas_socket(),
            latency_ms: None,
            error: Some(short_error(&error)),
        }
    }

    /// Surfaces an error without killing the UI: connection failures flip the footer,
    /// everything else becomes a notice.
    fn report(&self, context: &str, error: &IpcError) {
        eprintln!("[aurelia-rune] {context}: {error}");
        if is_connection_error(error) {
            self.emit(self.offline(error.to_string()));
        }
        self.emit(UiEvent::Failed {
            message: short_error(&error.to_string()),
        });
    }

    async fn request(&mut self, message: IpcMessage) -> Result<Vec<IpcEvent>, IpcError> {
        match tokio::time::timeout(REQUEST_TIMEOUT, self.client.request(&message)).await {
            Ok(result) => result,
            Err(_) => Err(IpcError::Server("o daemon não respondeu a tempo".to_owned())),
        }
    }

    async fn run(mut self, mut jobs: UnboundedReceiver<Job>) {
        eprintln!(
            "[aurelia-rune] socket={} nas={}",
            self.socket,
            self.client.uses_nas_socket()
        );
        loop {
            let job = match self.deferred.pop_front() {
                Some(job) => job,
                None => match jobs.recv().await {
                    Some(job) => job,
                    None => return,
                },
            };
            match job {
                Job::Boot => self.boot().await,
                Job::Open { chat_id } => self.open(chat_id).await,
                Job::ProjectState { chat_id } => self.project_state(chat_id).await,
                Job::FileList { chat_id } => self.file_list(chat_id).await,
                Job::Send { chat_id, text } => self.stream_turn(&mut jobs, chat_id, text).await,
                Job::Cancel { chat_id } => self.cancel(chat_id).await,
            }
        }
    }

    async fn boot(&mut self) {
        match self.client.ping().await {
            Ok(latency) => {
                let millis = latency.as_millis() as u64;
                eprintln!("[aurelia-rune] ping {} ms", millis);
                self.emit(self.online(Some(millis)));
            }
            Err(error) => {
                self.report("ping", &error);
                return;
            }
        }

        let request_id = self.next_request_id();
        let events = match self.request(IpcMessage::sessions(request_id)).await {
            Ok(events) => events,
            Err(error) => return self.report("sessions", &error),
        };
        let sessions: Vec<SessionInfo> = match parse_event(&events, EVENT_SESSIONS) {
            Ok(sessions) => sessions,
            Err(message) => return self.emit(UiEvent::Failed { message }),
        };

        let mut busy_chat = None;
        if let Some(first) = sessions.first() {
            let request_id = self.next_request_id();
            let runs = self
                .request(IpcMessage::run_list(first.chat_id, user_id(), request_id))
                .await
                .ok()
                .and_then(|events| parse_event::<Vec<RunInfo>>(&events, EVENT_RUN_LIST).ok());
            if runs.is_some_and(|runs| runs.iter().any(|run| run.state == "running")) {
                busy_chat = Some(first.chat_id);
            }
        }

        eprintln!("[aurelia-rune] sessions={}", sessions.len());
        let rows = sessions
            .into_iter()
            .map(|session| SessionRow {
                busy: busy_chat == Some(session.chat_id),
                chat_id: session.chat_id,
                title: if session.name.is_empty() {
                    format!("Sessão {}", session.chat_id)
                } else {
                    session.name
                },
                subtitle: match session.message_count {
                    1 => "1 mensagem".to_owned(),
                    count => format!("{count} mensagens"),
                },
            })
            .collect();
        self.emit(UiEvent::SessionsLoaded(rows));
    }

    async fn open(&mut self, chat_id: i64) {
        let request_id = self.next_request_id();
        let events = match self
            .request(IpcMessage::history(chat_id, user_id(), request_id))
            .await
        {
            Ok(events) => events,
            Err(error) => return self.report("history", &error),
        };
        match parse_event::<Vec<HistoryMessage>>(&events, EVENT_HISTORY) {
            Ok(messages) => {
                let rows = messages
                    .into_iter()
                    .filter(|message| !message.text.trim().is_empty())
                    .map(|message| HistoryRow {
                        user: message.sender == "user",
                        text: message.text,
                    })
                    .collect();
                self.emit(UiEvent::HistoryLoaded { chat_id, rows });
            }
            Err(message) => self.emit(UiEvent::Failed { message }),
        }
    }

    async fn project_state(&mut self, chat_id: i64) {
        let request_id = self.next_request_id();
        let events = match self
            .request(IpcMessage::project_state(chat_id, user_id(), request_id))
            .await
        {
            Ok(events) => events,
            Err(error) => return self.report("project_state", &error),
        };
        match parse_event::<ProjectStatePayload>(&events, EVENT_PROJECT_STATE) {
            Ok(state) => self.emit(UiEvent::ProjectLoaded {
                cwd: state.cwd,
                model: state.model,
            }),
            Err(message) => self.emit(UiEvent::Failed { message }),
        }
    }

    async fn file_list(&mut self, chat_id: i64) {
        let request_id = self.next_request_id();
        let events = match self
            .request(IpcMessage::file_list(chat_id, user_id(), request_id))
            .await
        {
            Ok(events) => events,
            Err(error) => return self.report("file_list", &error),
        };
        match parse_event::<Vec<GeneratedFile>>(&events, EVENT_FILE_LIST) {
            Ok(files) => self.emit(UiEvent::FilesLoaded {
                names: files
                    .into_iter()
                    .map(|file| {
                        if file.name.is_empty() {
                            file.rel_path
                        } else {
                            file.name
                        }
                    })
                    .filter(|name| !name.is_empty())
                    .collect(),
            }),
            Err(message) => self.emit(UiEvent::Failed { message }),
        }
    }

    async fn cancel(&mut self, chat_id: i64) {
        eprintln!("[aurelia-rune] run_cancel chat={chat_id}");
        let request_id = self.next_request_id();
        let message = IpcMessage::run_cancel(chat_id, user_id(), None, request_id);
        match tokio::time::timeout(Duration::from_secs(5), self.client.request(&message)).await {
            Ok(Ok(_)) => {}
            Ok(Err(error)) => eprintln!("[aurelia-rune] run_cancel falhou: {error}"),
            Err(_) => eprintln!("[aurelia-rune] run_cancel sem resposta a tempo"),
        }
    }

    async fn stream_turn(&mut self, jobs: &mut UnboundedReceiver<Job>, chat_id: i64, text: String) {
        let retry = text.clone();
        let request_id = self.next_request_id();
        let message = IpcMessage::send(chat_id, user_id(), text.clone(), vec![], vec![], request_id);
        let mut stream = match self.client.send(&message).await {
            Ok(stream) => stream,
            Err(error) => {
                self.report("send", &error);
                self.emit(UiEvent::StreamFailed {
                    chat_id,
                    message: short_error(&error.to_string()),
                    retry,
                });
                return;
            }
        };
        eprintln!(
            "[aurelia-rune] send chat={} bytes={}",
            chat_id,
            text.len()
        );
        self.emit(UiEvent::StreamStarted { chat_id, text });

        let mut pending = String::new();
        let mut timer: Option<std::pin::Pin<Box<tokio::time::Sleep>>> = None;

        loop {
            tokio::select! {
                incoming = jobs.recv() => {
                    match incoming {
                        Some(Job::Cancel { chat_id: target }) if target == chat_id => {
                            self.flush(&mut pending);
                            self.cancel(chat_id).await;
                            self.emit(UiEvent::StreamCancelled { chat_id });
                            return;
                        }
                        Some(job) => self.deferred.push_back(job),
                        None => {
                            self.flush(&mut pending);
                            self.cancel(chat_id).await;
                            return;
                        }
                    }
                }
                _ = async {
                    match timer.as_mut() {
                        Some(sleep) => sleep.as_mut().await,
                        None => std::future::pending().await,
                    }
                } => {
                    timer = None;
                    self.flush(&mut pending);
                }
                next = stream.next() => {
                    let event = match next {
                        Ok(Some(event)) => event,
                        Ok(None) => {
                            self.flush(&mut pending);
                            self.emit(UiEvent::StreamFailed {
                                chat_id,
                                message: "A conexão com o daemon foi encerrada.".to_owned(),
                                retry,
                            });
                            return;
                        }
                        Err(error) => {
                            self.flush(&mut pending);
                            self.report("stream", &error);
                            self.emit(UiEvent::StreamFailed {
                                chat_id,
                                message: short_error(&error.to_string()),
                                retry,
                            });
                            return;
                        }
                    };

                    match event.msg_type.as_str() {
                        EVENT_ACK => {}
                        EVENT_STREAM_CHUNK => {
                            pending.push_str(&event.body);
                            if timer.is_none() {
                                timer = Some(Box::pin(tokio::time::sleep(Duration::from_millis(
                                    CHUNK_FLUSH_MS,
                                ))));
                            }
                        }
                        EVENT_MESSAGE => {
                            // The daemon answers short replies with a full message instead of
                            // chunks; it is the canonical text and replaces anything streamed.
                            pending.clear();
                            timer = None;
                            if !event.body.is_empty() {
                                self.emit(UiEvent::StreamMessage { text: event.body.clone() });
                            }
                        }
                        EVENT_PROGRESS => {
                            if let Ok(progress) = serde_json::from_str::<ProgressPayload>(&event.body) {
                                let label = progress_label(&progress);
                                self.emit(UiEvent::StreamProgress { label });
                            }
                        }
                        EVENT_RUN_STATE => {
                            let state: serde_json::Value =
                                serde_json::from_str(&event.body).unwrap_or_default();
                            match state["state"].as_str().unwrap_or_default() {
                                "cancelled" | "canceled" => {
                                    self.flush(&mut pending);
                                    self.emit(UiEvent::StreamCancelled { chat_id });
                                    return;
                                }
                                "failed" => {
                                    self.flush(&mut pending);
                                    let message = state["error"]
                                        .as_str()
                                        .filter(|error| !error.is_empty())
                                        .unwrap_or("erro desconhecido do daemon");
                                    self.emit(UiEvent::StreamFailed {
                                        chat_id,
                                        message: short_error(message),
                                        retry,
                                    });
                                    return;
                                }
                                _ => {}
                            }
                        }
                        EVENT_STREAM_END => {
                            self.flush(&mut pending);
                            self.emit(UiEvent::StreamDone { chat_id });
                            return;
                        }
                        EVENT_ERROR => {
                            self.flush(&mut pending);
                            let message = if event.error.is_empty() {
                                "erro desconhecido do daemon".to_owned()
                            } else {
                                event.error.clone()
                            };
                            self.emit(UiEvent::StreamFailed {
                                chat_id,
                                message: short_error(&message),
                                retry,
                            });
                            return;
                        }
                        _ => {}
                    }
                }
            }
        }
    }

    fn flush(&self, pending: &mut String) {
        if pending.is_empty() {
            return;
        }
        let text = std::mem::take(pending);
        self.emit(UiEvent::StreamChunk { text });
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn progress_states_map_to_portuguese_labels() {
        let label = |state: &str, elapsed: i64| {
            progress_label(&ProgressPayload {
                state: state.to_owned(),
                elapsed_ms: elapsed,
                ..ProgressPayload::default()
            })
        };
        assert_eq!(label("working", 0), "Aurelia trabalhando…");
        assert_eq!(label("waiting", 0), "Aguardando o modelo…");
        assert_eq!(label("stall_warning", 12_400), "Sem resposta há 12s…");
        assert_eq!(label("stall_urgent", 45_000), "Ainda aguardando há 45s…");
    }

    #[test]
    fn common_errors_are_shortened_to_one_line() {
        assert_eq!(short_error("a\n b   c"), "a b c");
        assert!(short_error(&"x".repeat(400)).chars().count() <= 120);
    }
}