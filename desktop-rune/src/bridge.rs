//! Live bridge to the Aurelia daemon over `aurelia-ipc`.
//!
//! One OS thread ("aurelia-ipc") owns a `current_thread` tokio runtime and a single
//! `mpsc` job queue. The UI never awaits IPC: it posts a [`Job`] and gets [`UiEvent`]s
//! back through `AppHandle::update`, applied by pure `State` methods.
//!
//! Stream chunks are coalesced in the worker and flushed every `CHUNK_FLUSH_MS` (or at
//! the end of the turn), so a fast model does not rebuild the transcript per token.

use std::collections::{HashSet, VecDeque};
use std::ffi::OsString;
use std::fs::{self, File, OpenOptions};
use std::io::{self, Write};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU64, Ordering};
use std::time::{Duration, Instant, SystemTime};

use base64::Engine;
use aurelia_ipc::{
    FileChunkPayload, FileEndPayload, FileStartPayload, GeneratedFile, HistoryMessage, IpcAttachment,
    IpcClient, IpcError, IpcEvent, IpcMessage, ProgressPayload, ProjectStatePayload, RunInfo,
    SessionInfo, TuiModelEntry, EVENT_ACK, EVENT_COMMAND_RESULT, EVENT_ERROR, EVENT_FILE,
    EVENT_FILE_CHUNK, EVENT_FILE_END, EVENT_FILE_LIST, EVENT_FILE_START, EVENT_HISTORY, EVENT_MESSAGE, EVENT_MODELS,
    EVENT_PROGRESS, EVENT_PROJECT_STATE, EVENT_RUN_LIST, EVENT_RUN_STATE, EVENT_SESSION_CREATED,
    EVENT_SESSION_RENAMED, EVENT_SESSIONS, EVENT_STREAM_CHUNK, EVENT_STREAM_END,
    MAX_ATTACHMENT_BYTES,
};
use serde::de::DeserializeOwned;
use serde::Deserialize;
use tokio::sync::mpsc::{self, UnboundedReceiver, UnboundedSender};

/// Coalescing window for `stream_chunk` events (the Tauri client uses 40 ms).
pub const CHUNK_FLUSH_MS: u64 = 50;

/// Upper bound for a single request/response exchange with the daemon.
const REQUEST_TIMEOUT: Duration = Duration::from_secs(20);

/// Upper bound for one downloaded file, mirroring the Tauri client.
const MAX_DOWNLOAD_BYTES: u64 = 100 * 1024 * 1024;

/// Coalescing window for download progress events.
const DOWNLOAD_FLUSH_MS: u128 = 100;

/// Destination state captured when the user confirms the path. Enqueued with the
/// download job and only compared, never recaptured, so a destination changed while
/// the job waits in the queue still requires a new confirmation.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct DestinationSnapshot {
    exists: bool,
    len: u64,
    modified: Option<SystemTime>,
    #[cfg(unix)]
    dev: u64,
    #[cfg(unix)]
    ino: u64,
}

impl DestinationSnapshot {
    /// Only NotFound means the destination is absent. A broken symlink or any other
    /// inspection failure is an error instead of being misread as absence.
    pub fn capture(path: &Path) -> Result<Self, String> {
        let link_meta = match fs::symlink_metadata(path) {
            Ok(meta) => meta,
            Err(error) if error.kind() == io::ErrorKind::NotFound => {
                return Ok(Self {
                    exists: false,
                    len: 0,
                    modified: None,
                    #[cfg(unix)]
                    dev: 0,
                    #[cfg(unix)]
                    ino: 0,
                });
            }
            Err(error) => {
                return Err(format!("não foi possível inspecionar o destino: {error}"));
            }
        };
        let meta = if link_meta.file_type().is_symlink() {
            match fs::metadata(path) {
                Ok(target) => target,
                Err(error) if error.kind() == io::ErrorKind::NotFound => {
                    return Err(format!(
                        "o destino é um symlink quebrado: {}",
                        path.display()
                    ));
                }
                Err(error) => {
                    return Err(format!("não foi possível inspecionar o destino: {error}"));
                }
            }
        } else {
            link_meta
        };
        #[cfg(unix)]
        use std::os::unix::fs::MetadataExt;
        Ok(Self {
            exists: true,
            len: meta.len(),
            modified: meta.modified().ok(),
            #[cfg(unix)]
            dev: meta.dev(),
            #[cfg(unix)]
            ino: meta.ino(),
        })
    }

    fn unchanged(&self, path: &Path) -> Result<bool, String> {
        Ok(Self::capture(path)? == *self)
    }
}

/// Identity of a temporary file, used so cleanup only removes the file this operation
/// created and never a path that someone else replaced in the meantime.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
struct FileIdentity {
    #[cfg(unix)]
    dev: u64,
    #[cfg(unix)]
    ino: u64,
}

impl FileIdentity {
    fn of(file: &File) -> io::Result<Self> {
        #[cfg(unix)]
        {
            use std::os::unix::fs::MetadataExt;
            let meta = file.metadata()?;
            Ok(Self { dev: meta.dev(), ino: meta.ino() })
        }
        #[cfg(not(unix))]
        {
            let _ = file;
            Ok(Self {})
        }
    }

    fn matches_metadata(&self, meta: &fs::Metadata) -> bool {
        #[cfg(unix)]
        {
            use std::os::unix::fs::MetadataExt;
            meta.dev() == self.dev && meta.ino() == self.ino
        }
        #[cfg(not(unix))]
        {
            let _ = meta;
            true
        }
    }

    fn matches_path(&self, path: &Path) -> bool {
        fs::symlink_metadata(path)
            .map(|meta| self.matches_metadata(&meta))
            .unwrap_or(false)
    }
}

/// Exclusive temporary file in the destination directory. Removing it on drop is the
/// only cleanup a failed download performs; the destination is never touched here.
struct OwnedTemp {
    path: PathBuf,
    identity: FileIdentity,
    published: bool,
}

impl OwnedTemp {
    fn create(dest: &Path) -> io::Result<(Self, File)> {
        static TEMP_COUNTER: AtomicU64 = AtomicU64::new(0);
        let parent = match dest.parent() {
            Some(parent) if !parent.as_os_str().is_empty() => parent,
            _ => Path::new("."),
        };
        let file_name = dest.file_name().ok_or_else(|| {
            io::Error::new(io::ErrorKind::InvalidInput, "destino sem nome de ficheiro")
        })?;
        for _ in 0..64 {
            let sequence = TEMP_COUNTER.fetch_add(1, Ordering::Relaxed);
            let mut temp_name = OsString::from(".");
            temp_name.push(file_name);
            temp_name.push(format!(".aurelia-{}-{sequence}.part", std::process::id()));
            let path = parent.join(temp_name);
            match OpenOptions::new().write(true).create_new(true).open(&path) {
                Ok(file) => match FileIdentity::of(&file) {
                    Ok(identity) => {
                        return Ok((Self { path, identity, published: false }, file));
                    }
                    Err(error) => {
                        let _ = fs::remove_file(&path);
                        return Err(error);
                    }
                },
                Err(error) if error.kind() == io::ErrorKind::AlreadyExists => continue,
                Err(error) => return Err(error),
            }
        }
        Err(io::Error::new(
            io::ErrorKind::AlreadyExists,
            "não foi possível reservar um temporário exclusivo",
        ))
    }
}

impl Drop for OwnedTemp {
    fn drop(&mut self) {
        if !self.published && self.identity.matches_path(&self.path) {
            let _ = fs::remove_file(&self.path);
        }
    }
}

/// Write sink for a download temporary; tests replace it to simulate write/flush failures.
trait ChunkWriter: Write {
    fn sync_all(&mut self) -> io::Result<()>;
}

struct FileWriter(File);

impl Write for FileWriter {
    fn write(&mut self, buf: &[u8]) -> io::Result<usize> {
        self.0.write(buf)
    }

    fn flush(&mut self) -> io::Result<()> {
        self.0.flush()
    }
}

impl ChunkWriter for FileWriter {
    fn sync_all(&mut self) -> io::Result<()> {
        self.0.sync_all()
    }
}

#[derive(Debug, PartialEq, Eq)]
enum DownloadError {
    TooLarge(i64),
    DuplicateStart,
    ChunkBeforeStart,
    EndBeforeStart,
    InvalidSequence { expected: i64, got: i64 },
    ExceedsAnnounced { announced: u64, written: u64, chunk: usize },
    ExceedsLimit,
    WriteFailed(String),
    FlushFailed(String),
    SizeMismatch { announced: u64, written: u64, reported: i64 },
    DestinationChanged,
    DestinationInspection(String),
    TempChanged(String),
    PublishFailed(String),
}

impl DownloadError {
    fn message(&self) -> String {
        match self {
            Self::TooLarge(size) => format!("ficheiro demasiado grande: {size} bytes"),
            Self::DuplicateStart => "file_start recebido mais de uma vez".to_owned(),
            Self::ChunkBeforeStart => "chunk recebido antes de file_start".to_owned(),
            Self::EndBeforeStart => "file_end recebido antes de file_start".to_owned(),
            Self::InvalidSequence { expected, got } => {
                format!("sequência inválida: esperava {expected}, recebeu {got}")
            }
            Self::ExceedsAnnounced { announced, written, chunk } => format!(
                "chunk excede o tamanho anunciado ({announced} bytes): escrito {written}, chunk {chunk}"
            ),
            Self::ExceedsLimit => "download excedeu o limite de 100 MB".to_owned(),
            Self::WriteFailed(error) => format!("falha ao gravar o ficheiro: {error}"),
            Self::FlushFailed(error) => format!("falha ao terminar o ficheiro: {error}"),
            Self::SizeMismatch { announced, written, reported } => format!(
                "tamanho final divergente: anunciado {announced}, escrito {written}, informado {reported}"
            ),
            Self::DestinationChanged => {
                "o destino mudou depois da confirmação; confirme o download novamente".to_owned()
            }
            Self::DestinationInspection(detail) => {
                format!("{detail}; confirme o download novamente")
            }
            Self::TempChanged(detail) => detail.clone(),
            Self::PublishFailed(error) => format!("falha ao publicar o ficheiro: {error}"),
        }
    }
}

/// Private download recorder: one declared start, sequence from 1, bytes within the
/// announced limit, flush + close before atomically replacing an unchanged destination.
struct DownloadRecorder {
    dest: PathBuf,
    confirmed: DestinationSnapshot,
    temp: OwnedTemp,
    writer: Option<Box<dyn ChunkWriter>>,
    announced: Option<u64>,
    next_seq: i64,
    written: u64,
}

impl DownloadRecorder {
    fn new(dest: &Path, confirmed: DestinationSnapshot) -> io::Result<Self> {
        Self::with_writer(dest, confirmed, |file| Box::new(FileWriter(file)))
    }

    fn with_writer<F>(dest: &Path, confirmed: DestinationSnapshot, wrap: F) -> io::Result<Self>
    where
        F: FnOnce(File) -> Box<dyn ChunkWriter>,
    {
        let (temp, file) = OwnedTemp::create(dest)?;
        Ok(Self {
            dest: dest.to_path_buf(),
            confirmed,
            temp,
            writer: Some(wrap(file)),
            announced: None,
            next_seq: 1,
            written: 0,
        })
    }

    fn start(&mut self, size: i64) -> Result<(), DownloadError> {
        if self.announced.is_some() {
            return Err(DownloadError::DuplicateStart);
        }
        if size <= 0 || size as u64 > MAX_DOWNLOAD_BYTES {
            return Err(DownloadError::TooLarge(size));
        }
        self.announced = Some(size as u64);
        Ok(())
    }

    fn chunk(&mut self, seq: i64, data: &[u8]) -> Result<u64, DownloadError> {
        let announced = self.announced.ok_or(DownloadError::ChunkBeforeStart)?;
        if seq != self.next_seq {
            return Err(DownloadError::InvalidSequence { expected: self.next_seq, got: seq });
        }
        let written = self.written + data.len() as u64;
        if written > MAX_DOWNLOAD_BYTES {
            return Err(DownloadError::ExceedsLimit);
        }
        if written > announced {
            return Err(DownloadError::ExceedsAnnounced {
                announced,
                written: self.written,
                chunk: data.len(),
            });
        }
        let Some(writer) = self.writer.as_mut() else {
            return Err(DownloadError::ChunkBeforeStart);
        };
        writer
            .write_all(data)
            .map_err(|error| DownloadError::WriteFailed(error.to_string()))?;
        self.written = written;
        self.next_seq += 1;
        Ok(written)
    }

    fn finish(self, reported_size: i64) -> Result<u64, DownloadError> {
        self.finish_with_hook(reported_size, |_| {})
    }

    fn finish_with_hook<F>(mut self, reported_size: i64, after_link: F) -> Result<u64, DownloadError>
    where
        F: FnOnce(&Path),
    {
        let announced = self.announced.ok_or(DownloadError::EndBeforeStart)?;
        if reported_size < 0 || reported_size as u64 != announced || self.written != announced {
            return Err(DownloadError::SizeMismatch {
                announced,
                written: self.written,
                reported: reported_size,
            });
        }
        let mut writer = self.writer.take().ok_or(DownloadError::EndBeforeStart)?;
        writer
            .flush()
            .map_err(|error| DownloadError::FlushFailed(error.to_string()))?;
        writer
            .sync_all()
            .map_err(|error| DownloadError::FlushFailed(error.to_string()))?;
        drop(writer);
        match self.confirmed.unchanged(&self.dest) {
            Ok(true) => {}
            Ok(false) => return Err(DownloadError::DestinationChanged),
            Err(detail) => return Err(DownloadError::DestinationInspection(detail)),
        }
        self.verify_temp_before_publish()?;
        self.publish(after_link)
    }

    fn verify_temp_before_publish(&self) -> Result<(), DownloadError> {
        let meta = fs::symlink_metadata(&self.temp.path).map_err(|error| {
            DownloadError::TempChanged(format!(
                "não foi possível inspecionar o temporário: {error}"
            ))
        })?;
        if !meta.file_type().is_file() || !self.temp.identity.matches_metadata(&meta) {
            return Err(DownloadError::TempChanged(
                "o temporário foi substituído antes da publicação".to_owned(),
            ));
        }
        if meta.len() != self.written {
            return Err(DownloadError::TempChanged(format!(
                "o temporário foi alterado antes da publicação (tamanho {} em vez de {})",
                meta.len(),
                self.written
            )));
        }
        Ok(())
    }

    fn publish<F>(mut self, after_link: F) -> Result<u64, DownloadError>
    where
        F: FnOnce(&Path),
    {
        if self.confirmed.exists {
            fs::rename(&self.temp.path, &self.dest)
                .map_err(|error| DownloadError::PublishFailed(error.to_string()))?;
            self.temp.published = true;
            return Ok(self.written);
        }
        match fs::hard_link(&self.temp.path, &self.dest) {
            Ok(()) => {
                after_link(&self.dest);
                let linked = fs::symlink_metadata(&self.dest).ok().is_some_and(|meta| {
                    meta.file_type().is_file()
                        && self.temp.identity.matches_metadata(&meta)
                        && meta.len() == self.written
                });
                if !linked {
                    // The destination no longer belongs to this operation (it was
                    // replaced after the link): never delete it. Drop still removes
                    // only this operation's own temporary.
                    return Err(DownloadError::TempChanged(
                        "o destino publicado não corresponde ao temporário verificado".to_owned(),
                    ));
                }
                // Destination now owns its link; Drop removes the temporary link when
                // it still belongs to this operation.
                Ok(self.written)
            }
            Err(error) if error.kind() == io::ErrorKind::AlreadyExists => {
                Err(DownloadError::DestinationChanged)
            }
            Err(error) => Err(DownloadError::PublishFailed(error.to_string())),
        }
    }
}

#[derive(Debug, PartialEq, Eq)]
enum DownloadStep {
    Pending,
    Progress(u64),
    Done { dest: String, size: u64 },
    Failed(String),
}

/// Protocol driver for one download: owns the recorder once file_start arrives and
/// drops it on every failure path so only this operation's temporary is removed.
struct DownloadTransfer {
    dest: PathBuf,
    confirmed: DestinationSnapshot,
    recorder: Option<DownloadRecorder>,
    last_emit: Instant,
}

fn parse_download_payload<T: DeserializeOwned>(body: &str, kind: &str) -> Result<T, String> {
    serde_json::from_str(body).map_err(|error| format!("{kind} inválido: {error}"))
}

impl DownloadTransfer {
    fn new(dest: PathBuf, confirmed: DestinationSnapshot) -> Self {
        Self { dest, confirmed, recorder: None, last_emit: Instant::now() }
    }

    fn fail(&mut self, message: String) -> DownloadStep {
        self.recorder = None;
        DownloadStep::Failed(message)
    }

    fn disconnect(&mut self) -> DownloadStep {
        self.fail("a conexão com o daemon foi encerrada".to_owned())
    }

    fn on_event(&mut self, msg_type: &str, body: &str, error: &str) -> DownloadStep {
        let outcome = match msg_type {
            EVENT_FILE_START => self.handle_start(body),
            EVENT_FILE_CHUNK => self.handle_chunk(body),
            EVENT_FILE_END => self.handle_end(body),
            EVENT_ERROR => Err(if error.is_empty() {
                "o daemon recusou o download".to_owned()
            } else {
                short_error(error)
            }),
            _ => return DownloadStep::Pending,
        };
        match outcome {
            Ok(step) => step,
            Err(message) => self.fail(message),
        }
    }

    fn handle_start(&mut self, body: &str) -> Result<DownloadStep, String> {
        let start: FileStartPayload = parse_download_payload(body, EVENT_FILE_START)?;
        if self.recorder.is_none() {
            let recorder = DownloadRecorder::new(&self.dest, self.confirmed.clone())
                .map_err(|error| format!("não foi possível criar o destino: {error}"))?;
            self.recorder = Some(recorder);
        }
        let recorder = self.recorder.as_mut().expect("recorder was just ensured");
        recorder.start(start.size).map_err(|error| error.message())?;
        self.last_emit = Instant::now();
        Ok(DownloadStep::Progress(0))
    }

    fn handle_chunk(&mut self, body: &str) -> Result<DownloadStep, String> {
        let chunk: FileChunkPayload = parse_download_payload(body, EVENT_FILE_CHUNK)?;
        let data = base64::engine::general_purpose::STANDARD
            .decode(chunk.data.as_bytes())
            .map_err(|error| format!("chunk base64 inválido: {error}"))?;
        let Some(recorder) = self.recorder.as_mut() else {
            return Err("chunk recebido antes de file_start".to_owned());
        };
        let written = recorder.chunk(chunk.seq, &data).map_err(|error| error.message())?;
        if self.last_emit.elapsed().as_millis() >= DOWNLOAD_FLUSH_MS {
            self.last_emit = Instant::now();
            Ok(DownloadStep::Progress(written))
        } else {
            Ok(DownloadStep::Pending)
        }
    }

    fn handle_end(&mut self, body: &str) -> Result<DownloadStep, String> {
        let end: FileEndPayload = parse_download_payload(body, EVENT_FILE_END)?;
        let Some(recorder) = self.recorder.take() else {
            return Err("file_end recebido antes de file_start".to_owned());
        };
        let size = recorder.finish(end.size).map_err(|error| error.message())?;
        Ok(DownloadStep::Done { dest: self.dest.display().to_string(), size })
    }
}

/// Best-effort display name for an attachment path.
fn attachment_name(path: &Path) -> String {
    path.file_name()
        .and_then(|name| name.to_str())
        .map(|name| name.to_owned())
        .unwrap_or_else(|| "anexo".to_owned())
}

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

/// One provider/model pair from the daemon's `models` event.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct ModelEntry {
    pub provider: String,
    pub id: String,
}

/// One generated file, keeping the daemon path needed by downloads.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct FileEntry {
    pub name: String,
    pub path: String,
    pub size: u64,
}

/// Work the UI hands to the worker thread.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Job {
    Boot,
    Open { chat_id: i64 },
    Send { chat_id: i64, text: String, attachments: Vec<PathBuf> },
    Cancel { chat_id: i64 },
    ProjectState { chat_id: i64 },
    FileList { chat_id: i64 },
    CreateSession { name: String },
    DeleteSession { chat_id: i64 },
    RenameSession { chat_id: i64, name: String },
    Models,
    Command { chat_id: i64, text: String },
    Download {
        chat_id: i64,
        path: String,
        dest: PathBuf,
        confirmed: DestinationSnapshot,
    },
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
    StreamChunk { chat_id: i64, text: String },
    /// Full (non-streamed) reply; replaces whatever was streamed so far.
    StreamMessage { chat_id: i64, text: String },
    StreamProgress { chat_id: i64, label: String },
    StreamDone { chat_id: i64 },
    StreamCancelled { chat_id: i64 },
    StreamFailed { chat_id: i64, message: String, retry: String },
    ProjectLoaded { cwd: String, model: String },
    FileGenerated { chat_id: i64, file: FileEntry },
    FilesLoaded { chat_id: i64, files: Vec<FileEntry> },
    ModelsLoaded(Vec<ModelEntry>),
    SessionCreated { chat_id: i64, name: String },
    SessionDeleted { chat_id: i64 },
    SessionRenamed { chat_id: i64, name: String },
    /// One slash command finished: `kind` mirrors the daemon's structured result.
    CommandDone { chat_id: i64, text: String, kind: String, data: serde_json::Value },
    DownloadProgress { path: String, bytes: u64 },
    DownloadDone { path: String, dest: String, size: u64 },
    DownloadFailed { path: String, message: String },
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

/// Payload of the daemon's `command_result` event.
#[derive(Debug, Clone, Default, Deserialize)]
struct CommandEnvelope {
    #[serde(default)]
    kind: String,
    #[serde(default)]
    text: String,
    #[serde(default)]
    data: Option<serde_json::Value>,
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

/// Valid generated-file metadata, both for live `file` events and `file_list`.
fn generated_file_entry(file: GeneratedFile) -> Option<FileEntry> {
    if file.path.trim().is_empty() {
        return None;
    }
    let name = if file.name.trim().is_empty() { file.rel_path } else { file.name };
    if name.trim().is_empty() {
        return None;
    }
    let size = u64::try_from(file.size).ok().filter(|size| *size > 0)?;
    Some(FileEntry { name, path: file.path, size })
}

fn parse_generated_file(body: &str) -> Option<FileEntry> {
    serde_json::from_str::<GeneratedFile>(body)
        .ok()
        .and_then(generated_file_entry)
}

fn file_generated_event(chat_id: i64, body: &str) -> Option<UiEvent> {
    parse_generated_file(body).map(|file| UiEvent::FileGenerated { chat_id, file })
}

fn generated_file_entries(files: Vec<GeneratedFile>) -> Vec<FileEntry> {
    let mut seen = HashSet::new();
    let mut entries = Vec::new();
    for file in files {
        let Some(entry) = generated_file_entry(file) else {
            continue;
        };
        if seen.insert(entry.path.clone()) {
            entries.push(entry);
        }
    }
    entries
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
                Job::Send { chat_id, text, attachments } => {
                    self.stream_turn(&mut jobs, chat_id, text, attachments).await
                }
                Job::Cancel { chat_id } => self.cancel(chat_id).await,
                Job::CreateSession { name } => self.create_session(name).await,
                Job::DeleteSession { chat_id } => self.delete_session(chat_id).await,
                Job::RenameSession { chat_id, name } => self.rename_session(chat_id, name).await,
                Job::Models => self.models().await,
                Job::Command { chat_id, text } => self.command(chat_id, text).await,
                Job::Download { chat_id, path, dest, confirmed } => {
                    self.download(chat_id, path, dest, confirmed).await
                }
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
                chat_id,
                files: generated_file_entries(files),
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

    async fn stream_turn(
        &mut self,
        jobs: &mut UnboundedReceiver<Job>,
        chat_id: i64,
        text: String,
        attachment_paths: Vec<PathBuf>,
    ) {
        let retry = text.clone();
        let attachments = match self.prepare_attachments(&attachment_paths).await {
            Ok(attachments) => attachments,
            Err(message) => {
                self.emit(UiEvent::StreamFailed { chat_id, message, retry });
                return;
            }
        };
        let request_id = self.next_request_id();
        let message = IpcMessage::send(chat_id, user_id(), text.clone(), vec![], attachments, request_id);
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
                            self.flush(chat_id, &mut pending);
                            self.cancel(chat_id).await;
                            self.emit(UiEvent::StreamCancelled { chat_id });
                            return;
                        }
                        Some(job) => self.deferred.push_back(job),
                        None => {
                            self.flush(chat_id, &mut pending);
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
                    self.flush(chat_id, &mut pending);
                }
                next = stream.next() => {
                    let event = match next {
                        Ok(Some(event)) => event,
                        Ok(None) => {
                            self.flush(chat_id, &mut pending);
                            self.emit(UiEvent::StreamFailed {
                                chat_id,
                                message: "A conexão com o daemon foi encerrada.".to_owned(),
                                retry,
                            });
                            return;
                        }
                        Err(error) => {
                            self.flush(chat_id, &mut pending);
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
                                self.emit(UiEvent::StreamMessage { chat_id, text: event.body.clone() });
                            }
                        }
                        EVENT_PROGRESS => {
                            if let Ok(progress) = serde_json::from_str::<ProgressPayload>(&event.body) {
                                let label = progress_label(&progress);
                                self.emit(UiEvent::StreamProgress { chat_id, label });
                            }
                        }
                        EVENT_FILE => {
                            if let Some(generated) = file_generated_event(chat_id, &event.body) {
                                self.emit(generated);
                            }
                        }
                        EVENT_RUN_STATE => {
                            let state: serde_json::Value =
                                serde_json::from_str(&event.body).unwrap_or_default();
                            match state["state"].as_str().unwrap_or_default() {
                                "cancelled" | "canceled" => {
                                    self.flush(chat_id, &mut pending);
                                    self.emit(UiEvent::StreamCancelled { chat_id });
                                    return;
                                }
                                "failed" => {
                                    self.flush(chat_id, &mut pending);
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
                            self.flush(chat_id, &mut pending);
                            self.emit(UiEvent::StreamDone { chat_id });
                            return;
                        }
                        EVENT_ERROR => {
                            self.flush(chat_id, &mut pending);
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

    /// Attachments for a send: the NAS socket uploads in chunks, the local socket sends paths.
    async fn prepare_attachments(&mut self, paths: &[PathBuf]) -> Result<Vec<IpcAttachment>, String> {
        let mut attachments = Vec::new();
        for path in paths {
            let name = attachment_name(path);
            if self.client.uses_nas_socket() {
                let size = tokio::fs::metadata(path).await.map(|meta| meta.len()).unwrap_or(0);
                if size as usize > MAX_ATTACHMENT_BYTES {
                    return Err(short_error(&format!("Arquivo {name} passou de 25 MB")));
                }
                let upload_id = self
                    .client
                    .upload_file(&name, "document", "application/octet-stream", path)
                    .await
                    .map_err(|error| short_error(&error.to_string()))?;
                attachments.push(IpcAttachment {
                    upload_id: Some(upload_id),
                    path: String::new(),
                    name: Some(name),
                });
            } else {
                attachments.push(IpcAttachment {
                    upload_id: None,
                    path: path.display().to_string(),
                    name: Some(name),
                });
            }
        }
        Ok(attachments)
    }

    async fn create_session(&mut self, name: String) {
        let request_id = self.next_request_id();
        let events = match self
            .request(IpcMessage::session_create(name.clone(), request_id))
            .await
        {
            Ok(events) => events,
            Err(error) => return self.report("session_create", &error),
        };
        match parse_event::<SessionInfo>(&events, EVENT_SESSION_CREATED) {
            Ok(info) => self.emit(UiEvent::SessionCreated {
                chat_id: info.chat_id,
                name: if info.name.is_empty() { name } else { info.name },
            }),
            Err(message) => self.emit(UiEvent::Failed { message }),
        }
    }

    async fn delete_session(&mut self, chat_id: i64) {
        let request_id = self.next_request_id();
        match self
            .request(IpcMessage::session_delete(chat_id, request_id))
            .await
        {
            Ok(_) => self.emit(UiEvent::SessionDeleted { chat_id }),
            Err(error) => self.report("session_delete", &error),
        }
    }

    async fn rename_session(&mut self, chat_id: i64, name: String) {
        let request_id = self.next_request_id();
        let events = match self
            .request(IpcMessage::session_rename(chat_id, name.clone(), request_id))
            .await
        {
            Ok(events) => events,
            Err(error) => return self.report("session_rename", &error),
        };
        match parse_event::<SessionInfo>(&events, EVENT_SESSION_RENAMED) {
            Ok(info) => self.emit(UiEvent::SessionRenamed {
                chat_id: info.chat_id,
                name: if info.name.is_empty() { name } else { info.name },
            }),
            Err(message) => self.emit(UiEvent::Failed { message }),
        }
    }

    async fn models(&mut self) {
        let request_id = self.next_request_id();
        let events = match self
            .request(IpcMessage::models(user_id(), request_id))
            .await
        {
            Ok(events) => events,
            Err(error) => return self.report("models", &error),
        };
        match parse_event::<Vec<TuiModelEntry>>(&events, EVENT_MODELS) {
            Ok(models) => self.emit(UiEvent::ModelsLoaded(
                models
                    .into_iter()
                    .filter(|model| !model.id.is_empty())
                    .map(|model| ModelEntry { provider: model.provider, id: model.id })
                    .collect(),
            )),
            Err(message) => self.emit(UiEvent::Failed { message }),
        }
    }

    async fn command(&mut self, chat_id: i64, text: String) {
        let request_id = self.next_request_id();
        let events = match self
            .request(IpcMessage::command(chat_id, user_id(), text, request_id))
            .await
        {
            Ok(events) => events,
            Err(error) => {
                self.report("command", &error);
                self.emit(UiEvent::CommandDone {
                    chat_id,
                    text: short_error(&error.to_string()),
                    kind: "error".to_owned(),
                    data: serde_json::Value::Null,
                });
                return;
            }
        };
        let mut output = String::new();
        let mut envelope: Option<CommandEnvelope> = None;
        for event in &events {
            match event.msg_type.as_str() {
                EVENT_MESSAGE => {
                    if !output.is_empty() {
                        output.push('\n');
                    }
                    output.push_str(&event.body);
                }
                EVENT_COMMAND_RESULT => {
                    envelope = serde_json::from_str::<CommandEnvelope>(&event.body).ok();
                }
                _ => {}
            }
        }
        let payload = envelope.unwrap_or(CommandEnvelope {
            kind: "text".to_owned(),
            text: output,
            data: None,
        });
        let kind = if payload.kind.is_empty() { "text".to_owned() } else { payload.kind };
        self.emit(UiEvent::CommandDone {
            chat_id,
            text: payload.text,
            kind,
            data: payload.data.unwrap_or(serde_json::Value::Null),
        });
    }

    /// Streams a daemon file into dest, publishing only after validation and atomic rename.
    async fn download(
        &mut self,
        chat_id: i64,
        path: String,
        dest: PathBuf,
        confirmed: DestinationSnapshot,
    ) {
        let request_id = self.next_request_id();
        let message = IpcMessage::file_download(chat_id, user_id(), path.clone(), request_id);
        let mut stream = match self.client.send(&message).await {
            Ok(stream) => stream,
            Err(error) => {
                self.report("file_download", &error);
                self.emit(UiEvent::DownloadFailed {
                    path,
                    message: short_error(&error.to_string()),
                });
                return;
            }
        };
        let mut transfer = DownloadTransfer::new(dest.clone(), confirmed);
        loop {
            let event = match stream.next().await {
                Ok(Some(event)) => event,
                Ok(None) => {
                    let DownloadStep::Failed(message) = transfer.disconnect() else {
                        unreachable!("disconnect always fails");
                    };
                    self.emit(UiEvent::DownloadFailed { path, message });
                    return;
                }
                Err(error) => {
                    self.report("file_download", &error);
                    let DownloadStep::Failed(message) =
                        transfer.fail(short_error(&error.to_string()))
                    else {
                        unreachable!("fail always fails");
                    };
                    self.emit(UiEvent::DownloadFailed { path, message });
                    return;
                }
            };
            match transfer.on_event(&event.msg_type, &event.body, &event.error) {
                DownloadStep::Pending => {}
                DownloadStep::Progress(bytes) => {
                    self.emit(UiEvent::DownloadProgress { path: path.clone(), bytes });
                }
                DownloadStep::Done { dest, size } => {
                    self.emit(UiEvent::DownloadProgress { path: path.clone(), bytes: size });
                    self.emit(UiEvent::DownloadDone { path, dest, size });
                    return;
                }
                DownloadStep::Failed(message) => {
                    self.emit(UiEvent::DownloadFailed { path, message });
                    return;
                }
            }
        }
    }

    fn flush(&self, chat_id: i64, pending: &mut String) {
        if pending.is_empty() {
            return;
        }
        let text = std::mem::take(pending);
        self.emit(UiEvent::StreamChunk { chat_id, text });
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

    #[test]
    fn realistic_file_event_parses_and_invalid_metadata_is_rejected() {
        let body = r#"{"path":"/home/maneschy/Aurelia/groups/igoreaurelia/general/arquivo-teste.txt","rel_path":"arquivo-teste.txt","name":"arquivo-teste.txt","size":42,"mod_time":"2026-12-16T12:00:00Z","run_id":"run-1"}"#;
        assert_eq!(
            parse_generated_file(body),
            Some(FileEntry {
                name: "arquivo-teste.txt".into(),
                path: "/home/maneschy/Aurelia/groups/igoreaurelia/general/arquivo-teste.txt".into(),
                size: 42,
            })
        );

        let fallback_name = r#"{"path":"/tmp/arquivo-teste.txt","rel_path":"arquivo-teste.txt","size":42}"#;
        assert_eq!(
            parse_generated_file(fallback_name).map(|file| file.name),
            Some("arquivo-teste.txt".into())
        );
        assert!(parse_generated_file("{not json").is_none());
        assert!(parse_generated_file(r#"{"name":"sem-caminho.txt","size":42}"#).is_none());
        assert!(parse_generated_file(r#"{"path":"/tmp/a.txt","name":"a.txt","size":0}"#).is_none());
        assert!(parse_generated_file(r#"{"path":"/tmp/a.txt","name":"a.txt","size":-1}"#).is_none());
        assert!(parse_generated_file(r#"{"path":"/tmp/a.txt","rel_path":"","name":"","size":42}"#).is_none());
    }

    #[test]
    fn realistic_file_event_maps_to_the_delivering_chat() {
        let body = r#"{"path":"/home/maneschy/Aurelia/groups/igoreaurelia/general/arquivo-teste.txt","rel_path":"arquivo-teste.txt","name":"arquivo-teste.txt","size":42,"mod_time":"2026-12-16T12:00:00Z","run_id":"run-1"}"#;
        assert_eq!(
            file_generated_event(-9_000_001, body),
            Some(UiEvent::FileGenerated {
                chat_id: -9_000_001,
                file: FileEntry {
                    name: "arquivo-teste.txt".into(),
                    path: "/home/maneschy/Aurelia/groups/igoreaurelia/general/arquivo-teste.txt".into(),
                    size: 42,
                },
            })
        );
        assert_eq!(file_generated_event(-9_000_001, "not json"), None);
        assert_eq!(file_generated_event(-9_000_001, r#"{"path":"","name":"x","size":1}"#), None);
    }

    #[test]
    fn file_list_entries_filter_invalid_rows_and_deduplicate_by_path() {
        let entries = generated_file_entries(vec![
            GeneratedFile {
                path: "/tmp/arquivo-teste.txt".into(),
                rel_path: "arquivo-teste.txt".into(),
                name: "arquivo-teste.txt".into(),
                size: 42,
                ..GeneratedFile::default()
            },
            GeneratedFile {
                path: "/tmp/arquivo-teste.txt".into(),
                rel_path: "arquivo-teste.txt".into(),
                name: "arquivo-teste.txt".into(),
                size: 42,
                ..GeneratedFile::default()
            },
            GeneratedFile {
                path: "".into(),
                rel_path: "sem-caminho.txt".into(),
                name: "sem-caminho.txt".into(),
                size: 10,
                ..GeneratedFile::default()
            },
            GeneratedFile {
                path: "/tmp/outro.txt".into(),
                name: "outro.txt".into(),
                size: 7,
                ..GeneratedFile::default()
            },
        ]);
        assert_eq!(
            entries,
            vec![
                FileEntry {
                    name: "arquivo-teste.txt".into(),
                    path: "/tmp/arquivo-teste.txt".into(),
                    size: 42,
                },
                FileEntry {
                    name: "outro.txt".into(),
                    path: "/tmp/outro.txt".into(),
                    size: 7,
                },
            ]
        );
    }

    use std::fs::{self, File};
    use std::io::{self, Write};
    use std::sync::atomic::{AtomicU64, Ordering};

    struct TempDir(PathBuf);

    impl TempDir {
        fn new(name: &str) -> Self {
            static NEXT: AtomicU64 = AtomicU64::new(0);
            let unique = NEXT.fetch_add(1, Ordering::Relaxed);
            let dir = std::env::temp_dir().join(format!(
                "aurelia-rune-test-{}-{name}-{unique}",
                std::process::id()
            ));
            fs::create_dir_all(&dir).expect("create isolated test dir");
            Self(dir)
        }

        fn path(&self, name: &str) -> PathBuf {
            self.0.join(name)
        }
    }

    impl Drop for TempDir {
        fn drop(&mut self) {
            let _ = fs::remove_dir_all(&self.0);
        }
    }

    fn dir_entries(dir: &Path) -> Vec<String> {
        let mut names: Vec<String> = fs::read_dir(dir)
            .expect("read test dir")
            .map(|entry| entry.expect("dir entry").file_name().to_string_lossy().into_owned())
            .collect();
        names.sort();
        names
    }

    fn start_body(size: i64) -> String {
        serde_json::json!({"path": "saida.bin", "name": "saida.bin", "size": size}).to_string()
    }

    fn chunk_body(seq: i64, data: &[u8]) -> String {
        serde_json::json!({"seq": seq, "data": base64::engine::general_purpose::STANDARD.encode(data)}).to_string()
    }

    fn end_body(size: i64) -> String {
        serde_json::json!({"path": "saida.bin", "size": size}).to_string()
    }

    fn start_ok(transfer: &mut DownloadTransfer, size: i64) {
        assert!(matches!(
            transfer.on_event(EVENT_FILE_START, &start_body(size), ""),
            DownloadStep::Progress(0)
        ));
    }

    fn chunk_ok(transfer: &mut DownloadTransfer, seq: i64, data: &[u8]) {
        assert!(matches!(
            transfer.on_event(EVENT_FILE_CHUNK, &chunk_body(seq, data), ""),
            DownloadStep::Progress(_) | DownloadStep::Pending
        ));
    }

    fn new_transfer(dest: &Path) -> DownloadTransfer {
        let confirmed = DestinationSnapshot::capture(dest).expect("capture destination snapshot");
        DownloadTransfer::new(dest.to_path_buf(), confirmed)
    }

    fn failed_message(step: DownloadStep) -> String {
        match step {
            DownloadStep::Failed(message) => message,
            other => panic!("expected failure, got {other:?}"),
        }
    }

    struct WriteFailWriter {
        _file: File,
    }

    impl Write for WriteFailWriter {
        fn write(&mut self, _buf: &[u8]) -> io::Result<usize> {
            Err(io::Error::from_raw_os_error(28))
        }

        fn flush(&mut self) -> io::Result<()> {
            Ok(())
        }
    }

    impl ChunkWriter for WriteFailWriter {
        fn sync_all(&mut self) -> io::Result<()> {
            Ok(())
        }
    }

    struct FlushFailWriter(File);

    impl Write for FlushFailWriter {
        fn write(&mut self, buf: &[u8]) -> io::Result<usize> {
            self.0.write(buf)
        }

        fn flush(&mut self) -> io::Result<()> {
            Err(io::Error::from_raw_os_error(28))
        }
    }

    impl ChunkWriter for FlushFailWriter {
        fn sync_all(&mut self) -> io::Result<()> {
            Ok(())
        }
    }

    struct SyncFailWriter(File);

    impl Write for SyncFailWriter {
        fn write(&mut self, buf: &[u8]) -> io::Result<usize> {
            self.0.write(buf)
        }

        fn flush(&mut self) -> io::Result<()> {
            Ok(())
        }
    }

    impl ChunkWriter for SyncFailWriter {
        fn sync_all(&mut self) -> io::Result<()> {
            Err(io::Error::from_raw_os_error(28))
        }
    }

    #[test]
    fn refusal_before_start_preserves_existing_destination() {
        let dir = TempDir::new("refusal");
        let dest = dir.path("saida.bin");
        fs::write(&dest, b"original intacto").unwrap();

        let mut transfer = new_transfer(&dest);
        let message = failed_message(transfer.on_event(EVENT_ERROR, "", "acesso negado"));
        assert!(message.contains("acesso negado"), "{message}");
        assert_eq!(fs::read(&dest).unwrap(), b"original intacto");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);

        let mut transfer = new_transfer(&dest);
        let message = failed_message(transfer.on_event(EVENT_ERROR, "", ""));
        assert!(message.contains("recusou"), "{message}");
        assert_eq!(fs::read(&dest).unwrap(), b"original intacto");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);
    }

    #[test]
    fn premature_disconnect_and_end_without_start_preserve_original() {
        let dir = TempDir::new("premature");
        let dest = dir.path("saida.bin");
        fs::write(&dest, b"original").unwrap();

        let mut transfer = new_transfer(&dest);
        start_ok(&mut transfer, 4);
        chunk_ok(&mut transfer, 1, b"ab");
        let message = failed_message(transfer.disconnect());
        assert!(message.contains("encerrada"), "{message}");
        assert_eq!(fs::read(&dest).unwrap(), b"original");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);

        let mut transfer = new_transfer(&dest);
        let message = failed_message(transfer.on_event(EVENT_FILE_END, &end_body(0), ""));
        assert!(message.contains("file_start"), "{message}");
        assert_eq!(fs::read(&dest).unwrap(), b"original");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);

        let mut transfer = new_transfer(&dest);
        start_ok(&mut transfer, 4);
        let message = failed_message(transfer.on_event(EVENT_FILE_END, &end_body(4), ""));
        assert!(message.contains("tamanho"), "{message}");
        assert_eq!(fs::read(&dest).unwrap(), b"original");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);
    }

    #[test]
    fn chunk_before_start_is_rejected() {
        let dir = TempDir::new("chunk-before-start");
        let dest = dir.path("saida.bin");
        fs::write(&dest, b"original").unwrap();

        let mut transfer = new_transfer(&dest);
        let message = failed_message(transfer.on_event(EVENT_FILE_CHUNK, &chunk_body(1, b"x"), ""));
        assert!(message.contains("file_start"), "{message}");
        assert_eq!(fs::read(&dest).unwrap(), b"original");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);
    }

    #[test]
    fn duplicate_start_is_rejected() {
        let dir = TempDir::new("duplicate-start");
        let dest = dir.path("saida.bin");
        fs::write(&dest, b"original").unwrap();

        let mut transfer = new_transfer(&dest);
        start_ok(&mut transfer, 2);
        let message = failed_message(transfer.on_event(EVENT_FILE_START, &start_body(2), ""));
        assert!(message.contains("file_start"), "{message}");
        assert_eq!(fs::read(&dest).unwrap(), b"original");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);
    }

    #[test]
    fn sequence_must_start_at_one_and_be_contiguous() {
        let dir = TempDir::new("sequence");
        let dest = dir.path("saida.bin");
        fs::write(&dest, b"original").unwrap();

        let scenarios: Vec<(&str, Vec<(i64, &[u8])>)> = vec![
            ("seq_zero", vec![(0, b"a")]),
            ("seq_skips_one", vec![(2, b"a")]),
            ("seq_negative", vec![(-1, b"a")]),
            ("seq_repeated", vec![(1, b"a"), (1, b"b")]),
            ("seq_gap", vec![(1, b"a"), (3, b"b")]),
        ];
        for (label, chunks) in scenarios {
            let mut transfer = new_transfer(&dest);
            start_ok(&mut transfer, 4);
            let mut failed = false;
            for (index, (seq, data)) in chunks.iter().enumerate() {
                let step = transfer.on_event(EVENT_FILE_CHUNK, &chunk_body(*seq, data), "");
                if let DownloadStep::Failed(message) = step {
                    assert!(message.contains("sequência"), "{label}: {message}");
                    assert_eq!(index + 1, chunks.len(), "{label} failed too late");
                    failed = true;
                    break;
                }
            }
            assert!(failed, "{label} should be rejected");
            assert_eq!(fs::read(&dest).unwrap(), b"original", "{label} altered original");
            assert_eq!(dir_entries(&dir.0), vec!["saida.bin"], "{label} left a partial");
        }
    }

    #[test]
    fn declared_size_and_final_size_must_match_written_bytes() {
        let dir = TempDir::new("sizes");
        let dest = dir.path("saida.bin");
        fs::write(&dest, b"original").unwrap();

        for size in [0i64, -1, MAX_DOWNLOAD_BYTES as i64 + 1] {
            let mut transfer = new_transfer(&dest);
            let message = failed_message(transfer.on_event(EVENT_FILE_START, &start_body(size), ""));
            assert!(message.contains("ficheiro demasiado grande"), "{size}: {message}");
            assert_eq!(fs::read(&dest).unwrap(), b"original");
            assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);
        }

        let mut transfer = new_transfer(&dest);
        start_ok(&mut transfer, 2);
        let message = failed_message(transfer.on_event(EVENT_FILE_CHUNK, &chunk_body(1, b"tres"), ""));
        assert!(message.contains("anunciado"), "{message}");
        assert_eq!(fs::read(&dest).unwrap(), b"original");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);

        let mut transfer = new_transfer(&dest);
        start_ok(&mut transfer, 4);
        chunk_ok(&mut transfer, 1, b"ab");
        let message = failed_message(transfer.on_event(EVENT_FILE_END, &end_body(4), ""));
        assert!(message.contains("tamanho"), "{message}");
        assert_eq!(fs::read(&dest).unwrap(), b"original");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);

        let mut transfer = new_transfer(&dest);
        start_ok(&mut transfer, 2);
        chunk_ok(&mut transfer, 1, b"ab");
        let message = failed_message(transfer.on_event(EVENT_FILE_END, &end_body(3), ""));
        assert!(message.contains("tamanho"), "{message}");
        assert_eq!(fs::read(&dest).unwrap(), b"original");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);
    }

    #[test]
    fn disk_full_write_failure_preserves_original_and_removes_partial() {
        let dir = TempDir::new("disk-full");
        let dest = dir.path("saida.bin");
        fs::write(&dest, b"original").unwrap();

        let confirmed = DestinationSnapshot::capture(&dest).expect("capture destination snapshot");
        let mut recorder =
            DownloadRecorder::with_writer(&dest, confirmed, |file| {
                Box::new(WriteFailWriter { _file: file })
            })
            .expect("exclusive temporary");
        assert_eq!(dir_entries(&dir.0).len(), 2, "temporary was created next to destination");
        recorder.start(4).expect("start accepted");
        let error = recorder.chunk(1, b"1234").expect_err("disk full");
        assert!(matches!(error, DownloadError::WriteFailed(_)), "{error:?}");
        drop(recorder);

        assert_eq!(fs::read(&dest).unwrap(), b"original");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);
    }

    #[test]
    fn flush_or_sync_failure_preserves_original_and_removes_partial() {
        let dir = TempDir::new("flush-fail");
        let dest = dir.path("saida.bin");
        fs::write(&dest, b"original").unwrap();

        let confirmed = DestinationSnapshot::capture(&dest).expect("capture destination snapshot");
        let mut recorder =
            DownloadRecorder::with_writer(&dest, confirmed, |file| Box::new(FlushFailWriter(file)))
                .expect("exclusive temporary");
        recorder.start(4).expect("start accepted");
        recorder.chunk(1, b"1234").expect("chunk written");
        let error = recorder.finish(4).expect_err("flush fails");
        assert!(matches!(error, DownloadError::FlushFailed(_)), "{error:?}");
        assert_eq!(fs::read(&dest).unwrap(), b"original");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);

        let confirmed = DestinationSnapshot::capture(&dest).expect("capture destination snapshot");
        let mut recorder =
            DownloadRecorder::with_writer(&dest, confirmed, |file| Box::new(SyncFailWriter(file)))
                .expect("exclusive temporary");
        recorder.start(4).expect("start accepted");
        recorder.chunk(1, b"1234").expect("chunk written");
        let error = recorder.finish(4).expect_err("sync fails");
        assert!(matches!(error, DownloadError::FlushFailed(_)), "{error:?}");
        assert_eq!(fs::read(&dest).unwrap(), b"original");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);
    }

    #[test]
    fn validated_transfer_publishes_complete_file_and_replaces_previous() {
        let dir = TempDir::new("success-replace");
        let dest = dir.path("saida.bin");
        fs::write(&dest, b"versao antiga").unwrap();
        let sibling = dir.path("saida.bin.part");
        fs::write(&sibling, b"parcial de outro").unwrap();

        let mut transfer = new_transfer(&dest);
        start_ok(&mut transfer, 10);
        chunk_ok(&mut transfer, 1, b"confir");
        chunk_ok(&mut transfer, 2, b"mado");
        let step = transfer.on_event(EVENT_FILE_END, &end_body(10), "");
        match step {
            DownloadStep::Done { dest: reported, size } => {
                assert_eq!(reported, dest.display().to_string());
                assert_eq!(size, 10);
            }
            other => panic!("expected done, got {other:?}"),
        }
        assert_eq!(fs::read(&dest).unwrap(), b"confirmado");
        assert_eq!(fs::read(&sibling).unwrap(), b"parcial de outro");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin", "saida.bin.part"]);
    }

    #[test]
    fn validated_transfer_creates_destination_when_absent() {
        let dir = TempDir::new("success-new");
        let dest = dir.path("saida.bin");

        let mut transfer = new_transfer(&dest);
        start_ok(&mut transfer, 5);
        chunk_ok(&mut transfer, 1, b"hello");
        let step = transfer.on_event(EVENT_FILE_END, &end_body(5), "");
        match step {
            DownloadStep::Done { size, .. } => assert_eq!(size, 5),
            other => panic!("expected done, got {other:?}"),
        }
        assert_eq!(fs::read(&dest).unwrap(), b"hello");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);
    }

    #[test]
    fn destination_changed_after_confirmation_requires_new_confirmation() {
        let dir = TempDir::new("dest-changed");
        let dest = dir.path("saida.bin");
        fs::write(&dest, b"versao confirmada").unwrap();

        let mut transfer = new_transfer(&dest);
        start_ok(&mut transfer, 4);
        chunk_ok(&mut transfer, 1, b"novo");
        fs::write(&dest, b"alterado depois").unwrap();
        let message = failed_message(transfer.on_event(EVENT_FILE_END, &end_body(4), ""));
        assert!(message.contains("mudou"), "{message}");
        assert!(message.contains("confirme"), "{message}");
        assert_eq!(fs::read(&dest).unwrap(), b"alterado depois");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);
    }

    #[test]
    fn destination_created_after_confirmation_is_not_overwritten() {
        let dir = TempDir::new("dest-created");
        let dest = dir.path("saida.bin");

        let mut transfer = new_transfer(&dest);
        start_ok(&mut transfer, 4);
        chunk_ok(&mut transfer, 1, b"novo");
        fs::write(&dest, b"criado por outro").unwrap();
        let message = failed_message(transfer.on_event(EVENT_FILE_END, &end_body(4), ""));
        assert!(message.contains("mudou"), "{message}");
        assert_eq!(fs::read(&dest).unwrap(), b"criado por outro");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);
    }

    #[test]
    fn failure_cleanup_only_removes_its_own_partial() {
        let dir = TempDir::new("cleanup-ownership");
        let dest = dir.path("saida.bin");
        fs::write(&dest, b"original").unwrap();
        fs::write(dir.path("saida.bin.part"), b"alheio-1").unwrap();
        fs::write(dir.path(".saida.bin.part"), b"alheio-2").unwrap();

        let mut transfer = new_transfer(&dest);
        start_ok(&mut transfer, 4);
        chunk_ok(&mut transfer, 1, b"ab");
        assert_eq!(dir_entries(&dir.0).len(), 4, "own temporary plus destination and siblings");
        let _ = failed_message(transfer.disconnect());
        assert_eq!(fs::read(&dest).unwrap(), b"original");
        assert_eq!(fs::read(dir.path("saida.bin.part")).unwrap(), b"alheio-1");
        assert_eq!(fs::read(dir.path(".saida.bin.part")).unwrap(), b"alheio-2");
        assert_eq!(
            dir_entries(&dir.0),
            vec![".saida.bin.part", "saida.bin", "saida.bin.part"]
        );
    }

    #[test]
    fn destination_changed_while_job_waits_preserves_bytes() {
        let dir = TempDir::new("queue-changed");
        let dest = dir.path("saida.bin");
        fs::write(&dest, b"versao confirmada").unwrap();
        let confirmed = DestinationSnapshot::capture(&dest).expect("capture snapshot");
        let job = Job::Download {
            chat_id: 42,
            path: "saida.bin".into(),
            dest: dest.clone(),
            confirmed,
        };
        fs::write(&dest, b"alterado na fila").unwrap();
        let Job::Download { dest, confirmed, .. } = job else {
            unreachable!("job was built as Download");
        };
        let mut transfer = DownloadTransfer::new(dest.clone(), confirmed);
        start_ok(&mut transfer, 4);
        chunk_ok(&mut transfer, 1, b"novo");
        let message = failed_message(transfer.on_event(EVENT_FILE_END, &end_body(4), ""));
        assert!(message.contains("mudou"), "{message}");
        assert!(message.contains("confirme"), "{message}");
        assert_eq!(fs::read(&dest).unwrap(), b"alterado na fila");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);
    }

    #[test]
    fn destination_created_while_job_waits_preserves_bytes() {
        let dir = TempDir::new("queue-created");
        let dest = dir.path("saida.bin");
        let confirmed = DestinationSnapshot::capture(&dest).expect("capture snapshot");
        let job = Job::Download {
            chat_id: 42,
            path: "saida.bin".into(),
            dest: dest.clone(),
            confirmed,
        };
        fs::write(&dest, b"criado na fila").unwrap();
        let Job::Download { dest, confirmed, .. } = job else {
            unreachable!("job was built as Download");
        };
        let mut transfer = DownloadTransfer::new(dest.clone(), confirmed);
        start_ok(&mut transfer, 4);
        chunk_ok(&mut transfer, 1, b"novo");
        let message = failed_message(transfer.on_event(EVENT_FILE_END, &end_body(4), ""));
        assert!(message.contains("mudou"), "{message}");
        assert_eq!(fs::read(&dest).unwrap(), b"criado na fila");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);
    }

    #[cfg(unix)]
    #[test]
    fn broken_symlink_is_inspection_error_not_absence() {
        use std::os::unix::fs::symlink;
        let dir = TempDir::new("broken-symlink");
        let dest = dir.path("saida.bin");
        symlink(dir.path("nao-existe.bin"), &dest).unwrap();
        let error = DestinationSnapshot::capture(&dest).expect_err("broken symlink must fail");
        assert!(error.contains("symlink quebrado"), "{error}");
        let absent = dir.path("ausente.bin");
        let snapshot = DestinationSnapshot::capture(&absent).expect("absence is valid");
        assert!(!snapshot.exists, "only NotFound is absence");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);
    }

    #[cfg(unix)]
    #[test]
    fn destination_replaced_by_broken_symlink_fails_before_publish() {
        use std::os::unix::fs::symlink;
        let dir = TempDir::new("broken-symlink-late");
        let dest = dir.path("saida.bin");
        fs::write(&dest, b"original").unwrap();
        let mut transfer = new_transfer(&dest);
        start_ok(&mut transfer, 4);
        chunk_ok(&mut transfer, 1, b"novo");
        fs::remove_file(&dest).unwrap();
        symlink(dir.path("nao-existe.bin"), &dest).unwrap();
        let message = failed_message(transfer.on_event(EVENT_FILE_END, &end_body(4), ""));
        assert!(message.contains("symlink quebrado"), "{message}");
        assert!(message.contains("confirme"), "{message}");
        assert!(fs::symlink_metadata(&dest).unwrap().file_type().is_symlink());
        assert!(!dir.path("nao-existe.bin").exists());
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);
    }

    #[test]
    fn replaced_temporary_same_size_is_not_published_or_deleted() {
        let dir = TempDir::new("temp-replaced");
        let dest = dir.path("saida.bin");
        fs::write(&dest, b"original").unwrap();
        let mut transfer = new_transfer(&dest);
        start_ok(&mut transfer, 4);
        chunk_ok(&mut transfer, 1, b"novo");
        let temp = dir_entries(&dir.0)
            .into_iter()
            .find(|name| name != "saida.bin")
            .expect("temporary exists");
        let temp_path = dir.path(&temp);
        fs::remove_file(&temp_path).unwrap();
        fs::write(&temp_path, b"XXXX").unwrap();
        let message = failed_message(transfer.on_event(EVENT_FILE_END, &end_body(4), ""));
        assert!(message.contains("substituído"), "{message}");
        assert_eq!(fs::read(&dest).unwrap(), b"original");
        assert_eq!(fs::read(&temp_path).unwrap(), b"XXXX", "substitute must survive");
        let mut expected = vec![temp, "saida.bin".to_owned()];
        expected.sort();
        assert_eq!(dir_entries(&dir.0), expected);
    }

    #[test]
    fn altered_temporary_size_is_not_published() {
        let dir = TempDir::new("temp-altered");
        let dest = dir.path("saida.bin");
        fs::write(&dest, b"original").unwrap();
        let mut transfer = new_transfer(&dest);
        start_ok(&mut transfer, 2);
        chunk_ok(&mut transfer, 1, b"ab");
        let temp = dir_entries(&dir.0)
            .into_iter()
            .find(|name| name != "saida.bin")
            .expect("temporary exists");
        let temp_path = dir.path(&temp);
        let mut file = fs::OpenOptions::new().append(true).open(&temp_path).unwrap();
        file.write_all(b"EXTRA").unwrap();
        drop(file);
        let message = failed_message(transfer.on_event(EVENT_FILE_END, &end_body(2), ""));
        assert!(message.contains("alterado"), "{message}");
        assert_eq!(fs::read(&dest).unwrap(), b"original");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);
    }

    #[test]
    fn post_link_replacement_does_not_delete_foreign_destination() {
        let dir = TempDir::new("post-link-replaced");
        let dest = dir.path("saida.bin");
        let foreign = dir.path("alheio.origem");
        fs::write(&foreign, b"alheio").unwrap();
        let confirmed = DestinationSnapshot::capture(&dest).expect("capture snapshot");
        assert!(!confirmed.exists);
        let mut recorder = DownloadRecorder::new(&dest, confirmed).expect("recorder");
        recorder.start(4).expect("start");
        recorder.chunk(1, b"novo").expect("chunk");

        let error = recorder
            .finish_with_hook(4, move |published| {
                fs::rename(&foreign, published).expect("replace published link");
            })
            .expect_err("divergent published destination must fail");

        assert!(matches!(error, DownloadError::TempChanged(_)), "{error:?}");
        assert_eq!(fs::read(&dest).unwrap(), b"alheio", "foreign file must survive");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"], "own temporary must be cleaned");
    }

    #[test]
    fn malformed_payloads_are_rejected_not_treated_as_zero() {
        let dir = TempDir::new("malformed");
        let dest = dir.path("saida.bin");
        fs::write(&dest, b"original").unwrap();

        let mut transfer = new_transfer(&dest);
        let message = failed_message(transfer.on_event(EVENT_FILE_START, "{not json", ""));
        assert!(message.contains("file_start inválido"), "{message}");
        assert_eq!(fs::read(&dest).unwrap(), b"original");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);

        let mut transfer = new_transfer(&dest);
        start_ok(&mut transfer, 2);
        let message = failed_message(transfer.on_event(EVENT_FILE_CHUNK, "{not json", ""));
        assert!(message.contains("file_chunk inválido"), "{message}");
        assert_eq!(fs::read(&dest).unwrap(), b"original");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);

        let mut transfer = new_transfer(&dest);
        start_ok(&mut transfer, 2);
        chunk_ok(&mut transfer, 1, b"ab");
        let message = failed_message(transfer.on_event(EVENT_FILE_END, "{not json", ""));
        assert!(message.contains("file_end inválido"), "{message}");
        assert_eq!(fs::read(&dest).unwrap(), b"original");
        assert_eq!(dir_entries(&dir.0), vec!["saida.bin"]);
    }
}