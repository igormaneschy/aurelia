//! Live bridge to the Aurelia daemon over `aurelia-ipc`.
//!
//! One OS thread ("aurelia-ipc") owns a `current_thread` tokio runtime and a single
//! `mpsc` job queue. The UI never awaits IPC: it posts a [`Job`] and gets [`UiEvent`]s
//! back through `AppHandle::update`, applied by pure `State` methods.
//!
//! Stream chunks are coalesced in the worker and flushed every `CHUNK_FLUSH_MS` (or at
//! the end of the turn), so a fast model does not rebuild the transcript per token.

use std::collections::{HashMap, HashSet};
use std::ffi::OsString;
use std::fs::{self, File, OpenOptions};
use std::io::{self, Write};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant, SystemTime};

use base64::Engine;
use aurelia_ipc::{
    FileChunkPayload, FileEndPayload, FileStartPayload, GeneratedFile, HistoryMessage, IpcAttachment,
    IpcClient, IpcError, IpcEvent, IpcImage, IpcMessage, ProgressPayload, ProjectStateContinuity,
    ProjectStatePayload, RunGapPayload,
    RunInfo, RunStatePayload, SessionInfo, TuiModelEntry, EVENT_ACK, EVENT_COMMAND_RESULT, EVENT_ERROR,
    EVENT_FILE, EVENT_FILE_CHUNK, EVENT_FILE_END, EVENT_FILE_LIST, EVENT_FILE_START, EVENT_HISTORY,
    EVENT_MESSAGE, EVENT_MODELS, EVENT_PROGRESS, EVENT_PROJECT_STATE, EVENT_RUN_GAP, EVENT_RUN_LIST,
    EVENT_RUN_STATE, EVENT_SESSION_CREATED, EVENT_SESSION_RENAMED, EVENT_SESSIONS, EVENT_STREAM_CHUNK,
    EVENT_STREAM_END, MAX_ATTACHMENT_BYTES,
};
use serde::de::DeserializeOwned;
use serde::Deserialize;
use tokio::sync::mpsc::{self, UnboundedReceiver, UnboundedSender};
use tokio::sync::{Notify, Semaphore};

/// Coalescing window for `stream_chunk` events (the Tauri client uses 40 ms).
pub const CHUNK_FLUSH_MS: u64 = 50;

/// Upper bound for a single request/response exchange with the daemon.
const REQUEST_TIMEOUT: Duration = Duration::from_secs(20);

/// Upper bound for a run_cancel request/response exchange.
const CANCEL_TIMEOUT: Duration = Duration::from_secs(5);

/// Maximum number of concurrent stream/attach connections.
const MAX_CONCURRENT_STREAMS: usize = 4;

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
    pub timestamp: Option<i64>,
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
    pub mod_time: Option<i64>,
}

/// Work the UI hands to the worker thread.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Job {
    Boot,
    Open { chat_id: i64 },
    Send {
        chat_id: i64,
        text: String,
        attachments: Vec<PathBuf>,
        item_id: Option<u64>,
    },
    Cancel {
        chat_id: i64,
        run_id: Option<String>,
        item_id: Option<u64>,
    },
    ProjectState { chat_id: i64 },
    FileList { chat_id: i64 },
    CreateSession { name: String },
    DeleteSession { chat_id: i64 },
    RenameSession { chat_id: i64, name: String },
    Models,
    Command {
        chat_id: i64,
        text: String,
        item_id: Option<u64>,
    },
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
    /// Latest terminal run per chat, used to restore unread state after reopening the app.
    LatestRuns { runs: Vec<(i64, String)> },
    HistoryLoaded { chat_id: i64, rows: Vec<HistoryRow> },
    StreamStarted {
        chat_id: i64,
        item_id: Option<u64>,
        run_id: String,
        text: String,
    },
    StreamResumed {
        chat_id: i64,
        item_id: Option<u64>,
        run_id: String,
        seq: u64,
    },
    StreamChunk {
        chat_id: i64,
        item_id: Option<u64>,
        run_id: String,
        seq: u64,
        text: String,
    },
    /// Full (non-streamed) reply; replaces whatever was streamed so far.
    StreamMessage {
        chat_id: i64,
        item_id: Option<u64>,
        run_id: String,
        seq: u64,
        text: String,
    },
    StreamProgress {
        chat_id: i64,
        item_id: Option<u64>,
        run_id: String,
        seq: u64,
        label: String,
    },
    StreamGap {
        chat_id: i64,
        run_id: String,
        seq: u64,
        dropped: u64,
    },
    StreamDone {
        chat_id: i64,
        item_id: Option<u64>,
        run_id: String,
        seq: u64,
    },
    StreamCancelled {
        chat_id: i64,
        item_id: Option<u64>,
        run_id: String,
    },
    StreamFailed {
        chat_id: i64,
        item_id: Option<u64>,
        run_id: String,
        message: String,
        retry: String,
    },
    CancelUnconfirmed {
        chat_id: i64,
        run_id: String,
        message: String,
    },
    ProjectLoaded {
        chat_id: i64,
        cwd: String,
        model: String,
        continuity: Option<ProjectStateContinuity>,
    },
    FileGenerated { chat_id: i64, file: FileEntry },
    FilesLoaded { chat_id: i64, files: Vec<FileEntry> },
    ModelsLoaded(Vec<ModelEntry>),
    SessionCreated { chat_id: i64, name: String },
    SessionDeleted { chat_id: i64 },
    SessionRenamed { chat_id: i64, name: String },
    /// One slash command finished: `kind` mirrors the daemon's structured result.
    CommandDone {
        chat_id: i64,
        item_id: Option<u64>,
        text: String,
        kind: String,
        data: serde_json::Value,
    },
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
    pub fn spawn(post: impl Fn(UiEvent) + Send + Sync + Clone + 'static) -> Bridge {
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

fn parse_rfc3339_seconds(raw: &str) -> Option<i64> {
    let s = raw.trim();
    if s.len() < 19 {
        return None;
    }
    let year: i64 = s.get(0..4)?.parse().ok()?;
    let month: i64 = s.get(5..7)?.parse().ok()?;
    let day: i64 = s.get(8..10)?.parse().ok()?;
    let hour: i64 = s.get(11..13)?.parse().ok()?;
    let minute: i64 = s.get(14..16)?.parse().ok()?;
    let second: i64 = s.get(17..19)?.parse().ok()?;
    if !(1..=12).contains(&month)
        || !(1..=31).contains(&day)
        || !(0..=23).contains(&hour)
        || !(0..=59).contains(&minute)
        || !(0..=60).contains(&second)
    {
        return None;
    }
    let y = year - i64::from(month <= 2);
    let era = if y >= 0 { y } else { y - 399 } / 400;
    let yoe = y - era * 400;
    let mp = (month + 9) % 12;
    let doy = (153 * mp + 2) / 5 + day - 1;
    let doe = yoe * 365 + yoe / 4 - yoe / 100 + doy;
    let days = era * 146_097 + doe - 719_468;
    let mut total = days * 86_400 + hour * 3_600 + minute * 60 + second;
    let tail = &s[19..];
    let tz = tail.trim_start_matches(|c: char| c == '.' || c.is_ascii_digit());
    if let Some(sign_index) = tz.find(['+', '-']) {
        let sign = if tz.as_bytes()[sign_index] == b'+' { 1 } else { -1 };
        let offset = &tz[sign_index + 1..];
        let off_h: i64 = offset.get(0..2)?.parse().ok()?;
        let off_m: i64 = offset.get(3..5)?.parse().ok()?;
        total -= sign * (off_h * 3_600 + off_m * 60);
    }
    Some(total)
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
    let mod_time = parse_rfc3339_seconds(&file.mod_time);
    Some(FileEntry { name, path: file.path, size, mod_time })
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

#[derive(Clone, Copy, Debug)]
struct Timeouts {
    request: Duration,
    cancel: Duration,
}

impl Default for Timeouts {
    fn default() -> Self {
        Self { request: REQUEST_TIMEOUT, cancel: CANCEL_TIMEOUT }
    }
}

static REQUEST_SEQUENCE: AtomicU64 = AtomicU64::new(0);

fn next_request_id() -> String {
    let sequence = REQUEST_SEQUENCE.fetch_add(1, Ordering::Relaxed) + 1;
    format!("rune-{}-{}", std::process::id(), sequence)
}

#[derive(Clone, Debug)]
struct ActiveStreamSnapshot {
    generation: u64,
    item_id: Option<u64>,
    run_id: String,
    cancel_requested: bool,
}

struct ActiveStream {
    generation: u64,
    item_id: Option<u64>,
    run_id: String,
    last_seq: u64,
    cancel_requested: bool,
}

#[derive(Default)]
struct RegistryInner {
    next_generation: u64,
    active: HashMap<i64, ActiveStream>,
    last_seq_by_run: HashMap<String, u64>,
}

#[derive(Clone)]
struct RunRegistry {
    inner: Arc<Mutex<RegistryInner>>,
    notify: Arc<Notify>,
}

impl RunRegistry {
    fn new() -> Self {
        Self { inner: Arc::new(Mutex::new(RegistryInner::default())), notify: Arc::new(Notify::new()) }
    }

    fn register(&self, chat_id: i64, item_id: Option<u64>, run_id: Option<String>) -> u64 {
        let generation = {
            let mut inner = self.inner.lock().unwrap();
            inner.next_generation += 1;
            let generation = inner.next_generation;
            inner.active.insert(
                chat_id,
                ActiveStream {
                    generation,
                    item_id,
                    run_id: run_id.unwrap_or_default(),
                    last_seq: 0,
                    cancel_requested: false,
                },
            );
            generation
        };
        self.notify.notify_waiters();
        generation
    }

    fn has_active(&self, chat_id: i64) -> bool {
        self.inner.lock().unwrap().active.contains_key(&chat_id)
    }

    fn snapshot(&self, chat_id: i64) -> Option<ActiveStreamSnapshot> {
        self.inner.lock().unwrap().active.get(&chat_id).map(|stream| ActiveStreamSnapshot {
            generation: stream.generation,
            item_id: stream.item_id,
            run_id: stream.run_id.clone(),
            cancel_requested: stream.cancel_requested,
        })
    }

    fn is_current(&self, chat_id: i64, generation: u64) -> bool {
        self.inner
            .lock()
            .unwrap()
            .active
            .get(&chat_id)
            .is_some_and(|stream| stream.generation == generation)
    }

    fn update_run_id(&self, chat_id: i64, generation: u64, run_id: &str) -> bool {
        if run_id.is_empty() {
            return false;
        }
        let mut inner = self.inner.lock().unwrap();
        let Some(stream) = inner.active.get_mut(&chat_id) else { return false };
        if stream.generation != generation {
            return false;
        }
        if stream.run_id.is_empty() {
            stream.run_id = run_id.to_owned();
        }
        true
    }

    fn update_seq(&self, chat_id: i64, generation: u64, seq: u64) -> bool {
        let mut inner = self.inner.lock().unwrap();
        let Some(stream) = inner.active.get_mut(&chat_id) else { return false };
        if stream.generation != generation {
            return false;
        }
        if seq > stream.last_seq {
            stream.last_seq = seq;
        }
        if !stream.run_id.is_empty() {
            let run_id = stream.run_id.clone();
            let last_seq = stream.last_seq;
            inner.last_seq_by_run.insert(run_id, last_seq);
        }
        true
    }

    fn last_seen_seq(&self, run_id: &str) -> Option<u64> {
        self.inner.lock().unwrap().last_seq_by_run.get(run_id).copied()
    }

    fn mark_cancel_requested(&self, chat_id: i64, run_id: Option<&str>) {
        let mut inner = self.inner.lock().unwrap();
        if let Some(stream) = inner.active.get_mut(&chat_id)
            && run_id.is_none_or(|id| id.is_empty() || stream.run_id.is_empty() || stream.run_id == id)
        {
            stream.cancel_requested = true;
        }
    }

    fn claim_terminal(&self, chat_id: i64, generation: u64) -> Option<ActiveStreamSnapshot> {
        let mut inner = self.inner.lock().unwrap();
        let matches = inner.active.get(&chat_id).is_some_and(|stream| stream.generation == generation);
        if !matches {
            return None;
        }
        let stream = inner.active.remove(&chat_id)?;
        if !stream.run_id.is_empty() {
            inner.last_seq_by_run.insert(stream.run_id.clone(), stream.last_seq);
        }
        Some(ActiveStreamSnapshot {
            generation: stream.generation,
            item_id: stream.item_id,
            run_id: stream.run_id,
            cancel_requested: stream.cancel_requested,
        })
    }

    fn claim_terminal_for_run(&self, chat_id: i64, run_id: &str) -> Option<ActiveStreamSnapshot> {
        let mut inner = self.inner.lock().unwrap();
        let matches = inner.active.get(&chat_id).is_some_and(|stream| {
            stream.run_id.is_empty() || run_id.is_empty() || stream.run_id == run_id
        });
        if !matches {
            return None;
        }
        let stream = inner.active.remove(&chat_id)?;
        if !stream.run_id.is_empty() {
            inner.last_seq_by_run.insert(stream.run_id.clone(), stream.last_seq);
        }
        Some(ActiveStreamSnapshot {
            generation: stream.generation,
            item_id: stream.item_id,
            run_id: stream.run_id,
            cancel_requested: stream.cancel_requested,
        })
    }

    fn notify_waiters(&self) {
        self.notify.notify_waiters();
    }
}

#[derive(Clone)]
struct Endpoint {
    socket: String,
    nas: bool,
}

struct Worker<P>
where
    P: Fn(UiEvent) + Sync + Send + Clone + 'static,
{
    client: IpcClient,
    socket: String,
    post: P,
    registry: RunRegistry,
    semaphore: Arc<Semaphore>,
    timeouts: Timeouts,
}

impl<P> Worker<P>
where
    P: Fn(UiEvent) + Sync + Send + Clone + 'static,
{
    fn new(client: IpcClient, socket: String, post: P) -> Self {
        Self::with_timeouts(client, socket, post, Timeouts::default())
    }

    fn with_timeouts(client: IpcClient, socket: String, post: P, timeouts: Timeouts) -> Self {
        Self {
            client,
            socket,
            post,
            registry: RunRegistry::new(),
            semaphore: Arc::new(Semaphore::new(MAX_CONCURRENT_STREAMS)),
            timeouts,
        }
    }

    fn emit(&self, event: UiEvent) {
        (self.post)(event);
    }

    fn endpoint(&self) -> Endpoint {
        Endpoint { socket: self.socket.clone(), nas: self.client.uses_nas_socket() }
    }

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
        match tokio::time::timeout(self.timeouts.request, self.client.request(&message)).await {
            Ok(result) => result,
            Err(_) => Err(IpcError::Server("o daemon não respondeu a tempo".to_owned())),
        }
    }

    fn spawn_send(
        &self,
        chat_id: i64,
        text: String,
        attachments: Vec<PathBuf>,
        item_id: Option<u64>,
    ) {
        let generation = self.registry.register(chat_id, item_id, None);
        let client = self.client.clone();
        let post = self.post.clone();
        let endpoint = self.endpoint();
        let registry = self.registry.clone();
        let semaphore = self.semaphore.clone();
        let timeouts = self.timeouts;
        tokio::spawn(stream_send_task(
            client,
            post,
            endpoint,
            registry,
            semaphore,
            timeouts,
            chat_id,
            item_id,
            generation,
            text,
            attachments,
        ));
    }

    fn spawn_attach(&self, chat_id: i64, run_id: String, after_seq: u64) {
        let generation = self.registry.register(chat_id, None, Some(run_id.clone()));
        let client = self.client.clone();
        let post = self.post.clone();
        let endpoint = self.endpoint();
        let registry = self.registry.clone();
        let semaphore = self.semaphore.clone();
        let timeouts = self.timeouts;
        tokio::spawn(stream_attach_task(
            client,
            post,
            endpoint,
            registry,
            semaphore,
            timeouts,
            chat_id,
            run_id,
            after_seq,
            generation,
        ));
    }

    fn spawn_cancel(&self, chat_id: i64, requested_run_id: Option<String>, item_id: Option<u64>) {
        let client = self.client.clone();
        let post = self.post.clone();
        let registry = self.registry.clone();
        let timeouts = self.timeouts;
        tokio::spawn(cancel_task(
            client,
            post,
            registry,
            timeouts,
            chat_id,
            requested_run_id,
            item_id,
        ));
    }

    async fn run(mut self, mut jobs: UnboundedReceiver<Job>) {
        eprintln!(
            "[aurelia-rune] socket={} nas={}",
            self.socket,
            self.client.uses_nas_socket()
        );
        loop {
            let job = match jobs.recv().await {
                Some(job) => job,
                None => return,
            };
            match job {
                Job::Boot => self.boot().await,
                Job::Open { chat_id } => self.open(chat_id).await,
                Job::ProjectState { chat_id } => self.project_state(chat_id).await,
                Job::FileList { chat_id } => self.file_list(chat_id).await,
                Job::Send { chat_id, text, attachments, item_id } => {
                    self.spawn_send(chat_id, text, attachments, item_id);
                }
                Job::Cancel { chat_id, run_id, item_id } => {
                    self.spawn_cancel(chat_id, run_id, item_id);
                }
                Job::CreateSession { name } => self.create_session(name).await,
                Job::DeleteSession { chat_id } => self.delete_session(chat_id).await,
                Job::RenameSession { chat_id, name } => self.rename_session(chat_id, name).await,
                Job::Models => self.models().await,
                Job::Command { chat_id, text, item_id } => self.command(chat_id, text, item_id).await,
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

        let request_id = next_request_id();
        let events = match self.request(IpcMessage::sessions(request_id)).await {
            Ok(events) => events,
            Err(error) => return self.report("sessions", &error),
        };
        let sessions: Vec<SessionInfo> = match parse_event(&events, EVENT_SESSIONS) {
            Ok(sessions) => sessions,
            Err(message) => return self.emit(UiEvent::Failed { message }),
        };

        let mut busy = HashSet::new();
        let mut running = Vec::new();
        let mut latest_terminal = Vec::new();
        for session in &sessions {
            let request_id = next_request_id();
            let runs = match tokio::time::timeout(
                self.timeouts.request,
                self.client.request(&IpcMessage::run_list(session.chat_id, user_id(), request_id)),
            )
            .await
            {
                Ok(Ok(events)) => parse_event::<Vec<RunInfo>>(&events, EVENT_RUN_LIST).unwrap_or_default(),
                _ => Vec::new(),
            };
            if let Some(run) = runs.iter().find(|run| run.state == "running" || run.state == "starting") {
                busy.insert(session.chat_id);
                if !self.registry.has_active(session.chat_id) {
                    let after_seq = self.registry.last_seen_seq(&run.run_id).unwrap_or(0);
                    running.push((session.chat_id, run.run_id.clone(), after_seq));
                }
            }
            if let Some(run) = runs
                .iter()
                .filter(|run| run.state != "running" && run.state != "starting")
                .max_by_key(|run| run.completed_at.clone().unwrap_or_else(|| run.started_at.clone()))
            {
                latest_terminal.push((session.chat_id, run.run_id.clone()));
            }
        }

        eprintln!("[aurelia-rune] sessions={}", sessions.len());
        let rows = sessions
            .into_iter()
            .map(|session| SessionRow {
                busy: busy.contains(&session.chat_id),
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
        if !latest_terminal.is_empty() {
            self.emit(UiEvent::LatestRuns { runs: latest_terminal });
        }
        for (chat_id, run_id, after_seq) in running {
            if self.registry.has_active(chat_id) {
                continue;
            }
            self.spawn_attach(chat_id, run_id, after_seq);
        }
    }

    async fn open(&mut self, chat_id: i64) {
        let request_id = next_request_id();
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
                        timestamp: parse_rfc3339_seconds(&message.timestamp),
                    })
                    .collect();
                self.emit(UiEvent::HistoryLoaded { chat_id, rows });
            }
            Err(message) => self.emit(UiEvent::Failed { message }),
        }
    }

    async fn project_state(&mut self, chat_id: i64) {
        let request_id = next_request_id();
        let events = match self
            .request(IpcMessage::project_state(chat_id, user_id(), request_id))
            .await
        {
            Ok(events) => events,
            Err(error) => return self.report("project_state", &error),
        };
        match parse_event::<ProjectStatePayload>(&events, EVENT_PROJECT_STATE) {
            Ok(state) => self.emit(UiEvent::ProjectLoaded {
                chat_id,
                cwd: state.cwd,
                model: state.model,
                continuity: state.continuity,
            }),
            Err(message) => self.emit(UiEvent::Failed { message }),
        }
    }

    async fn file_list(&mut self, chat_id: i64) {
        let request_id = next_request_id();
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

    async fn create_session(&mut self, name: String) {
        let request_id = next_request_id();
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
        let request_id = next_request_id();
        match self
            .request(IpcMessage::session_delete(chat_id, request_id))
            .await
        {
            Ok(_) => self.emit(UiEvent::SessionDeleted { chat_id }),
            Err(error) => self.report("session_delete", &error),
        }
    }

    async fn rename_session(&mut self, chat_id: i64, name: String) {
        let request_id = next_request_id();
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
        let request_id = next_request_id();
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

    async fn command(&mut self, chat_id: i64, text: String, item_id: Option<u64>) {
        let request_id = next_request_id();
        let events = match self
            .request(IpcMessage::command(chat_id, user_id(), text, request_id))
            .await
        {
            Ok(events) => events,
            Err(error) => {
                self.report("command", &error);
                self.emit(UiEvent::CommandDone {
                    chat_id,
                    item_id,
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
            item_id,
            text: payload.text,
            kind,
            data: payload.data.unwrap_or(serde_json::Value::Null),
        });
    }

    async fn download(
        &mut self,
        chat_id: i64,
        path: String,
        dest: PathBuf,
        confirmed: DestinationSnapshot,
    ) {
        let request_id = next_request_id();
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
}

fn report_task_error<P>(post: &P, endpoint: &Endpoint, context: &str, error: &IpcError)
where
    P: Fn(UiEvent) + Sync,
{
    eprintln!("[aurelia-rune] {context}: {error}");
    let message = short_error(&error.to_string());
    if is_connection_error(error) {
        post(UiEvent::Conn {
            online: false,
            socket: endpoint.socket.clone(),
            nas: endpoint.nas,
            latency_ms: None,
            error: Some(message.clone()),
        });
    }
    post(UiEvent::Failed { message });
}

fn image_media_type(path: &Path) -> Option<&'static str> {
    let extension = path.extension()?.to_str()?.to_ascii_lowercase();
    match extension.as_str() {
        "png" => Some("image/png"),
        "jpg" | "jpeg" => Some("image/jpeg"),
        "gif" => Some("image/gif"),
        "webp" => Some("image/webp"),
        _ => None,
    }
}

async fn prepare_attachments(
    client: &IpcClient,
    paths: &[PathBuf],
) -> Result<(Vec<IpcImage>, Vec<IpcAttachment>), String> {
    let mut images = Vec::new();
    let mut attachments = Vec::new();
    for path in paths {
        let name = attachment_name(path);
        let media_type = image_media_type(path);
        if client.uses_nas_socket() {
            let size = tokio::fs::metadata(path).await.map(|meta| meta.len()).unwrap_or(0);
            if size as usize > MAX_ATTACHMENT_BYTES {
                return Err(short_error(&format!("Arquivo {name} passou de 25 MB")));
            }
            if let Some(mime) = media_type {
                let upload_id = client
                    .upload_file(&name, "image", mime, path)
                    .await
                    .map_err(|error| short_error(&error.to_string()))?;
                images.push(IpcImage {
                    upload_id: Some(upload_id),
                    path: None,
                    data: None,
                    media_type: mime.to_owned(),
                });
            } else {
                let upload_id = client
                    .upload_file(&name, "document", "application/octet-stream", path)
                    .await
                    .map_err(|error| short_error(&error.to_string()))?;
                attachments.push(IpcAttachment {
                    upload_id: Some(upload_id),
                    path: String::new(),
                    name: Some(name),
                });
            }
        } else if let Some(mime) = media_type {
            images.push(IpcImage {
                upload_id: None,
                path: Some(path.display().to_string()),
                data: None,
                media_type: mime.to_owned(),
            });
        } else {
            attachments.push(IpcAttachment {
                upload_id: None,
                path: path.display().to_string(),
                name: Some(name),
            });
        }
    }
    Ok((images, attachments))
}

async fn fetch_history_rows(
    client: &IpcClient,
    chat_id: i64,
    timeout: Duration,
) -> Result<Vec<HistoryRow>, String> {
    let request_id = next_request_id();
    let request = IpcMessage::history(chat_id, user_id(), request_id);
    let events = match tokio::time::timeout(timeout, client.request(&request)).await {
        Ok(Ok(events)) => events,
        Ok(Err(error)) => return Err(short_error(&error.to_string())),
        Err(_) => return Err("tempo esgotado ao atualizar histórico".to_owned()),
    };
    let messages: Vec<HistoryMessage> = parse_event(&events, EVENT_HISTORY)?;
    Ok(messages
        .into_iter()
        .filter(|message| !message.text.trim().is_empty())
        .map(|message| HistoryRow {
            user: message.sender == "user",
            text: message.text,
            timestamp: parse_rfc3339_seconds(&message.timestamp),
        })
        .collect())
}

async fn refresh_history<P>(client: &IpcClient, post: &P, chat_id: i64, timeout: Duration)
where
    P: Fn(UiEvent) + Sync,
{
    match fetch_history_rows(client, chat_id, timeout).await {
        Ok(rows) => post(UiEvent::HistoryLoaded { chat_id, rows }),
        Err(error) => eprintln!("[aurelia-rune] atualização de histórico falhou: {error}"),
    }
}

#[derive(Clone, Debug, PartialEq, Eq)]
enum CancelState {
    Cancelled,
    Running,
    Other(String),
    Unknown,
}

async fn query_run_state(
    client: &IpcClient,
    chat_id: i64,
    run_id: &str,
    timeout: Duration,
) -> CancelState {
    let request = IpcMessage::run_list(chat_id, user_id(), next_request_id());
    let events = match tokio::time::timeout(timeout, client.request(&request)).await {
        Ok(Ok(events)) => events,
        _ => return CancelState::Unknown,
    };
    let runs: Vec<RunInfo> = match parse_event(&events, EVENT_RUN_LIST) {
        Ok(runs) => runs,
        Err(_) => return CancelState::Unknown,
    };
    let chosen = if !run_id.is_empty() {
        runs.iter()
            .find(|run| run.run_id == run_id)
            .or_else(|| runs.iter().find(|run| run.state == "running" || run.state == "starting"))
    } else {
        runs.iter()
            .find(|run| run.state == "running" || run.state == "starting")
            .or_else(|| runs.first())
    };
    match chosen.map(|run| run.state.as_str()) {
        Some("cancelled") | Some("canceled") => CancelState::Cancelled,
        Some("running") | Some("starting") => CancelState::Running,
        Some(other) => CancelState::Other(other.to_owned()),
        None => CancelState::Other("none".to_owned()),
    }
}

async fn confirm_cancel<P>(
    client: &IpcClient,
    post: &P,
    registry: &RunRegistry,
    timeout: Duration,
    chat_id: i64,
    run_id: &str,
    item_id: Option<u64>,
) where
    P: Fn(UiEvent) + Sync,
{
    match query_run_state(client, chat_id, run_id, timeout).await {
        CancelState::Cancelled => {
            let snapshot = registry.claim_terminal_for_run(chat_id, run_id);
            let (event_item_id, event_run_id) = match snapshot {
                Some(snapshot) => (
                    snapshot.item_id.or(item_id),
                    if snapshot.run_id.is_empty() { run_id.to_owned() } else { snapshot.run_id },
                ),
                None => (item_id, run_id.to_owned()),
            };
            post(UiEvent::StreamCancelled {
                chat_id,
                item_id: event_item_id,
                run_id: event_run_id,
            });
            registry.notify_waiters();
        }
        CancelState::Running => post(UiEvent::CancelUnconfirmed {
            chat_id,
            run_id: run_id.to_owned(),
            message: "Cancelamento não confirmado: a execução continua.".to_owned(),
        }),
        CancelState::Other(state) => post(UiEvent::CancelUnconfirmed {
            chat_id,
            run_id: run_id.to_owned(),
            message: format!("Cancelamento não confirmado: a execução já terminou ({state})."),
        }),
        CancelState::Unknown => post(UiEvent::CancelUnconfirmed {
            chat_id,
            run_id: run_id.to_owned(),
            message: "Cancelamento não confirmado: não foi possível consultar o estado da execução."
                .to_owned(),
        }),
    }
}

async fn cancel_task<P>(
    client: IpcClient,
    post: P,
    registry: RunRegistry,
    timeouts: Timeouts,
    chat_id: i64,
    requested_run_id: Option<String>,
    item_id: Option<u64>,
) where
    P: Fn(UiEvent) + Sync,
{
    let snapshot = registry.snapshot(chat_id);
    let run_id = requested_run_id
        .filter(|run_id| !run_id.is_empty())
        .or_else(|| snapshot.as_ref().map(|s| s.run_id.clone()).filter(|id| !id.is_empty()))
        .unwrap_or_default();
    if let Some(snapshot) = &snapshot
        && snapshot.run_id.is_empty()
        && !run_id.is_empty()
    {
        registry.update_run_id(chat_id, snapshot.generation, &run_id);
    }
    registry.mark_cancel_requested(chat_id, if run_id.is_empty() { None } else { Some(run_id.as_str()) });
    eprintln!("[aurelia-rune] run_cancel chat={chat_id} run={run_id}");
    let message = IpcMessage::run_cancel(
        chat_id,
        user_id(),
        if run_id.is_empty() { None } else { Some(run_id.clone()) },
        next_request_id(),
    );
    let mut accepted = false;
    match tokio::time::timeout(timeouts.cancel, client.request(&message)).await {
        Ok(Ok(events)) => {
            let text = events
                .iter()
                .filter(|event| event.msg_type == EVENT_MESSAGE)
                .map(|event| event.body.as_str())
                .collect::<Vec<_>>()
                .join(" ")
                .to_lowercase();
            if text.contains("nenhuma execução ativa") || text.contains("nenhuma execucao ativa") {
                eprintln!("[aurelia-rune] run_cancel: nenhuma execução ativa");
            } else {
                accepted = true;
            }
        }
        Ok(Err(error)) => eprintln!("[aurelia-rune] run_cancel falhou: {error}"),
        Err(_) => eprintln!("[aurelia-rune] run_cancel sem resposta a tempo"),
    }
    if accepted {
        let deadline = Instant::now() + timeouts.cancel;
        loop {
            if registry.snapshot(chat_id).is_none() {
                return;
            }
            if Instant::now() >= deadline {
                break;
            }
            tokio::time::sleep(Duration::from_millis(10)).await;
        }
    }
    confirm_cancel(
        &client,
        &post,
        &registry,
        timeouts.request,
        chat_id,
        &run_id,
        item_id,
    )
    .await;
}

fn flush_pending<P>(
    post: &P,
    chat_id: i64,
    item_id: Option<u64>,
    run_id: &str,
    seq: u64,
    pending: &mut String,
) where
    P: Fn(UiEvent) + Sync,
{
    if pending.is_empty() {
        return;
    }
    let text = std::mem::take(pending);
    post(UiEvent::StreamChunk {
        chat_id,
        item_id,
        run_id: run_id.to_owned(),
        seq,
        text,
    });
}

async fn finish_disconnected<P>(
    client: &IpcClient,
    post: &P,
    registry: &RunRegistry,
    timeout: Duration,
    chat_id: i64,
    item_id: Option<u64>,
    generation: u64,
    run_id: String,
    retry: String,
    fallback_message: String,
) where
    P: Fn(UiEvent) + Sync,
{
    let cancel_requested = registry
        .snapshot(chat_id)
        .is_some_and(|snapshot| snapshot.cancel_requested);
    if cancel_requested && !run_id.is_empty() {
        match query_run_state(client, chat_id, &run_id, timeout).await {
            CancelState::Cancelled => {
                if let Some(snapshot) = registry.claim_terminal(chat_id, generation) {
                    post(UiEvent::StreamCancelled {
                        chat_id,
                        item_id: snapshot.item_id.or(item_id),
                        run_id: if snapshot.run_id.is_empty() { run_id } else { snapshot.run_id },
                    });
                }
                registry.notify_waiters();
                return;
            }
            CancelState::Running => post(UiEvent::CancelUnconfirmed {
                chat_id,
                run_id: run_id.clone(),
                message: "Cancelamento não confirmado: a execução continua.".to_owned(),
            }),
            CancelState::Other(state) => post(UiEvent::CancelUnconfirmed {
                chat_id,
                run_id: run_id.clone(),
                message: format!("Cancelamento não confirmado: a execução já terminou ({state})."),
            }),
            CancelState::Unknown => post(UiEvent::CancelUnconfirmed {
                chat_id,
                run_id: run_id.clone(),
                message: "Cancelamento não confirmado: não foi possível consultar o estado da execução."
                    .to_owned(),
            }),
        }
    }
    if let Some(snapshot) = registry.claim_terminal(chat_id, generation) {
        post(UiEvent::StreamFailed {
            chat_id,
            item_id: snapshot.item_id.or(item_id),
            run_id: if snapshot.run_id.is_empty() { run_id } else { snapshot.run_id },
            message: fallback_message,
            retry,
        });
    }
    registry.notify_waiters();
}

async fn stream_send_task<P>(
    client: IpcClient,
    post: P,
    endpoint: Endpoint,
    registry: RunRegistry,
    semaphore: Arc<Semaphore>,
    timeouts: Timeouts,
    chat_id: i64,
    item_id: Option<u64>,
    generation: u64,
    text: String,
    attachment_paths: Vec<PathBuf>,
) where
    P: Fn(UiEvent) + Sync + Send + Clone + 'static,
{
    let _permit = match semaphore.acquire_owned().await {
        Ok(permit) => permit,
        Err(_) => return,
    };
    if !registry.is_current(chat_id, generation) {
        return;
    }
    let retry = text.clone();
    let (images, attachments) = match prepare_attachments(&client, &attachment_paths).await {
        Ok(parts) => parts,
        Err(message) => {
            if let Some(snapshot) = registry.claim_terminal(chat_id, generation) {
                post(UiEvent::StreamFailed {
                    chat_id,
                    item_id: snapshot.item_id.or(item_id),
                    run_id: snapshot.run_id,
                    message,
                    retry,
                });
            }
            registry.notify_waiters();
            return;
        }
    };
    let message = IpcMessage::send(chat_id, user_id(), text.clone(), images, attachments, next_request_id());
    let stream = match client.send(&message).await {
        Ok(stream) => stream,
        Err(error) => {
            report_task_error(&post, &endpoint, "send", &error);
            if let Some(snapshot) = registry.claim_terminal(chat_id, generation) {
                post(UiEvent::StreamFailed {
                    chat_id,
                    item_id: snapshot.item_id.or(item_id),
                    run_id: snapshot.run_id,
                    message: short_error(&error.to_string()),
                    retry,
                });
            }
            registry.notify_waiters();
            return;
        }
    };
    if !registry.is_current(chat_id, generation) {
        return;
    }
    eprintln!("[aurelia-rune] send chat={} bytes={}", chat_id, text.len());
    post(UiEvent::StreamStarted {
        chat_id,
        item_id,
        run_id: String::new(),
        text,
    });
    stream_loop(
        client,
        post,
        endpoint,
        registry,
        timeouts,
        stream,
        chat_id,
        item_id,
        generation,
        String::new(),
        0,
        retry,
        false,
    )
    .await;
}

async fn stream_attach_task<P>(
    client: IpcClient,
    post: P,
    endpoint: Endpoint,
    registry: RunRegistry,
    semaphore: Arc<Semaphore>,
    timeouts: Timeouts,
    chat_id: i64,
    run_id: String,
    after_seq: u64,
    generation: u64,
) where
    P: Fn(UiEvent) + Sync + Send + Clone + 'static,
{
    let _permit = match semaphore.acquire_owned().await {
        Ok(permit) => permit,
        Err(_) => return,
    };
    if !registry.is_current(chat_id, generation) {
        return;
    }
    let message = IpcMessage::run_attach(chat_id, user_id(), run_id.clone(), after_seq, next_request_id());
    let stream = match client.send(&message).await {
        Ok(stream) => stream,
        Err(error) => {
            report_task_error(&post, &endpoint, "run_attach", &error);
            if let Some(snapshot) = registry.claim_terminal(chat_id, generation) {
                post(UiEvent::StreamFailed {
                    chat_id,
                    item_id: snapshot.item_id,
                    run_id: if snapshot.run_id.is_empty() { run_id } else { snapshot.run_id },
                    message: short_error(&error.to_string()),
                    retry: String::new(),
                });
            }
            registry.notify_waiters();
            return;
        }
    };
    if !registry.is_current(chat_id, generation) {
        return;
    }
    eprintln!("[aurelia-rune] run_attach chat={chat_id} run={run_id} after_seq={after_seq}");
    post(UiEvent::StreamResumed {
        chat_id,
        item_id: None,
        run_id: run_id.clone(),
        seq: after_seq,
    });
    stream_loop(
        client,
        post,
        endpoint,
        registry,
        timeouts,
        stream,
        chat_id,
        None,
        generation,
        run_id,
        after_seq,
        String::new(),
        true,
    )
    .await;
}

#[allow(clippy::too_many_arguments)]
async fn stream_loop<P>(
    client: IpcClient,
    post: P,
    endpoint: Endpoint,
    registry: RunRegistry,
    timeouts: Timeouts,
    mut stream: aurelia_ipc::EventStream,
    chat_id: i64,
    item_id: Option<u64>,
    generation: u64,
    mut run_id: String,
    mut last_seq: u64,
    retry: String,
    _attach_mode: bool,
) where
    P: Fn(UiEvent) + Sync + Send + Clone + 'static,
{
    let mut pending = String::new();
    let mut timer: Option<std::pin::Pin<Box<tokio::time::Sleep>>> = None;
    loop {
        tokio::select! {
            _ = registry.notify.notified() => {
                if !registry.is_current(chat_id, generation) {
                    pending.clear();
                    return;
                }
            }
            _ = async {
                match timer.as_mut() {
                    Some(sleep) => sleep.as_mut().await,
                    None => std::future::pending().await,
                }
            } => {
                timer = None;
                flush_pending(&post, chat_id, item_id, &run_id, last_seq, &mut pending);
            }
            next = stream.next() => {
                let event = match next {
                    Ok(Some(event)) => event,
                    Ok(None) => {
                        flush_pending(&post, chat_id, item_id, &run_id, last_seq, &mut pending);
                        finish_disconnected(
                            &client,
                            &post,
                            &registry,
                            timeouts.request,
                            chat_id,
                            item_id,
                            generation,
                            run_id,
                            retry,
                            "A conexão com o daemon foi encerrada.".to_owned(),
                        )
                        .await;
                        return;
                    }
                    Err(error) => {
                        flush_pending(&post, chat_id, item_id, &run_id, last_seq, &mut pending);
                        report_task_error(&post, &endpoint, "stream", &error);
                        finish_disconnected(
                            &client,
                            &post,
                            &registry,
                            timeouts.request,
                            chat_id,
                            item_id,
                            generation,
                            run_id,
                            retry,
                            short_error(&error.to_string()),
                        )
                        .await;
                        return;
                    }
                };
                if !registry.is_current(chat_id, generation) {
                    pending.clear();
                    return;
                }
                if event.msg_type == EVENT_RUN_GAP {
                    let payload: RunGapPayload = serde_json::from_str(&event.body).unwrap_or_default();
                    if run_id.is_empty() && !event.run_id.is_empty() {
                        run_id = event.run_id.clone();
                        registry.update_run_id(chat_id, generation, &run_id);
                    }
                    let dropped = payload.dropped;
                    post(UiEvent::StreamGap {
                        chat_id,
                        run_id: run_id.clone(),
                        seq: event.seq,
                        dropped,
                    });
                    last_seq = last_seq.saturating_add(dropped);
                    registry.update_seq(chat_id, generation, last_seq);
                    refresh_history(&client, &post, chat_id, timeouts.request).await;
                    continue;
                }
                if !event.run_id.is_empty() {
                    if run_id.is_empty() {
                        run_id = event.run_id.clone();
                        registry.update_run_id(chat_id, generation, &run_id);
                    } else if run_id != event.run_id {
                        continue;
                    }
                }
                let seq = event.seq;
                if seq > 0 {
                    if last_seq > 0 && seq <= last_seq {
                        continue;
                    }
                    if seq > last_seq + 1 {
                        let dropped = seq - last_seq - 1;
                        post(UiEvent::StreamGap {
                            chat_id,
                            run_id: run_id.clone(),
                            seq,
                            dropped,
                        });
                        refresh_history(&client, &post, chat_id, timeouts.request).await;
                    }
                    last_seq = seq;
                    registry.update_seq(chat_id, generation, last_seq);
                }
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
                        pending.clear();
                        timer = None;
                        if !event.body.is_empty() {
                            post(UiEvent::StreamMessage {
                                chat_id,
                                item_id,
                                run_id: run_id.clone(),
                                seq,
                                text: event.body.clone(),
                            });
                        }
                    }
                    EVENT_PROGRESS => {
                        if let Ok(progress) = serde_json::from_str::<ProgressPayload>(&event.body) {
                            post(UiEvent::StreamProgress {
                                chat_id,
                                item_id,
                                run_id: run_id.clone(),
                                seq,
                                label: progress_label(&progress),
                            });
                        }
                    }
                    EVENT_FILE => {
                        if let Some(generated) = file_generated_event(chat_id, &event.body) {
                            post(generated);
                        }
                    }
                    EVENT_RUN_STATE => {
                        let state: RunStatePayload = serde_json::from_str(&event.body).unwrap_or_default();
                        if state.chat_id != 0 && state.chat_id != chat_id {
                            continue;
                        }
                        if !state.run_id.is_empty() {
                            if run_id.is_empty() {
                                run_id = state.run_id.clone();
                                registry.update_run_id(chat_id, generation, &run_id);
                            } else if run_id != state.run_id {
                                continue;
                            }
                        }
                        match state.state.as_str() {
                            "cancelled" | "canceled" => {
                                flush_pending(&post, chat_id, item_id, &run_id, last_seq, &mut pending);
                                if let Some(snapshot) = registry.claim_terminal(chat_id, generation) {
                                    post(UiEvent::StreamCancelled {
                                        chat_id,
                                        item_id: snapshot.item_id.or(item_id),
                                        run_id: if snapshot.run_id.is_empty() { run_id } else { snapshot.run_id },
                                    });
                                }
                                registry.notify_waiters();
                                return;
                            }
                            "failed" => {
                                flush_pending(&post, chat_id, item_id, &run_id, last_seq, &mut pending);
                                let message = if state.error.is_empty() {
                                    "erro desconhecido do daemon".to_owned()
                                } else {
                                    short_error(&state.error)
                                };
                                if let Some(snapshot) = registry.claim_terminal(chat_id, generation) {
                                    post(UiEvent::StreamFailed {
                                        chat_id,
                                        item_id: snapshot.item_id.or(item_id),
                                        run_id: if snapshot.run_id.is_empty() { run_id } else { snapshot.run_id },
                                        message,
                                        retry,
                                    });
                                }
                                registry.notify_waiters();
                                return;
                            }
                            "completed" => {
                                flush_pending(&post, chat_id, item_id, &run_id, last_seq, &mut pending);
                                if let Some(snapshot) = registry.claim_terminal(chat_id, generation) {
                                    post(UiEvent::StreamDone {
                                        chat_id,
                                        item_id: snapshot.item_id.or(item_id),
                                        run_id: if snapshot.run_id.is_empty() { run_id } else { snapshot.run_id },
                                        seq: last_seq,
                                    });
                                }
                                registry.notify_waiters();
                                return;
                            }
                            _ => {}
                        }
                    }
                    EVENT_STREAM_END => {
                        flush_pending(&post, chat_id, item_id, &run_id, last_seq, &mut pending);
                        if let Some(snapshot) = registry.claim_terminal(chat_id, generation) {
                            post(UiEvent::StreamDone {
                                chat_id,
                                item_id: snapshot.item_id.or(item_id),
                                run_id: if snapshot.run_id.is_empty() { run_id } else { snapshot.run_id },
                                seq: last_seq,
                            });
                        }
                        registry.notify_waiters();
                        return;
                    }
                    EVENT_ERROR => {
                        flush_pending(&post, chat_id, item_id, &run_id, last_seq, &mut pending);
                        let message = if event.error.is_empty() {
                            "erro desconhecido do daemon".to_owned()
                        } else {
                            short_error(&event.error)
                        };
                        if let Some(snapshot) = registry.claim_terminal(chat_id, generation) {
                            post(UiEvent::StreamFailed {
                                chat_id,
                                item_id: snapshot.item_id.or(item_id),
                                run_id: if snapshot.run_id.is_empty() { run_id } else { snapshot.run_id },
                                message,
                                retry,
                            });
                        }
                        registry.notify_waiters();
                        return;
                    }
                    _ => {}
                }
            }
        }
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
                mod_time: Some(parse_rfc3339_seconds("2026-12-16T12:00:00Z").unwrap()),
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
                    mod_time: Some(parse_rfc3339_seconds("2026-12-16T12:00:00Z").unwrap()),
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
                    mod_time: None,
                },
                FileEntry {
                    name: "outro.txt".into(),
                    path: "/tmp/outro.txt".into(),
                    size: 7,
                    mod_time: None,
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

    #[test]
    fn history_for_another_session_is_not_blocked_by_an_active_stream() {
        use std::io::{BufRead, BufReader, Write};
        use std::os::unix::net::UnixListener;
        use std::sync::mpsc as std_mpsc;

        let nonce = std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .unwrap()
            .as_millis()
            % 1_000_000;
        let dir = PathBuf::from(format!("/private/tmp/ar-b-{}-{nonce}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let socket = dir.join("aurelia.sock");
        let listener = UnixListener::bind(&socket).unwrap();
        let (release_tx, release_rx) = std_mpsc::channel::<()>();
        let release_rx = std::sync::Arc::new(std::sync::Mutex::new(release_rx));
        let server = std::thread::spawn(move || {
            for incoming in listener.incoming() {
                let Ok(stream) = incoming else { break };
                let release_rx = release_rx.clone();
                std::thread::spawn(move || {
                    let mut writer = stream.try_clone().unwrap();
                    let mut line = String::new();
                    let _ = BufReader::new(&stream).read_line(&mut line);
                    let Ok(request) = serde_json::from_str::<serde_json::Value>(&line) else { return };
                    match request["type"].as_str().unwrap_or_default() {
                        "send" => {
                            // Hold the stream open until the test releases it.
                            let _ = release_rx.lock().unwrap().recv();
                            let run_id = "run-a";
                            let _ = writer.write_all(
                                format!("{{\"type\":\"stream_chunk\",\"body\":\"ok\",\"run_id\":\"{run_id}\",\"seq\":1}}\n").as_bytes(),
                            );
                            let _ = writer.write_all(
                                format!("{{\"type\":\"run_state\",\"body\":\"{{\\\"run_id\\\":\\\"{run_id}\\\",\\\"chat_id\\\":-9000001,\\\"state\\\":\\\"completed\\\"}}\",\"run_id\":\"{run_id}\",\"seq\":2}}\n").as_bytes(),
                            );
                            let _ = writer.write_all(
                                format!("{{\"type\":\"stream_end\",\"done\":true,\"run_id\":\"{run_id}\",\"seq\":3}}\n").as_bytes(),
                            );
                        }
                        "history" => {
                            let _ = writer.write_all(b"{\"type\":\"history\",\"body\":\"[]\"}\n");
                            let _ = writer.write_all(b"{\"type\":\"stream_end\",\"done\":true}\n");
                        }
                        _ => {
                            let _ = writer.write_all(b"{\"type\":\"stream_end\",\"done\":true}\n");
                        }
                    }
                });
            }
        });

        let client = IpcClient::new(&socket);
        let (events_tx, events_rx) = std_mpsc::channel::<UiEvent>();
        let (jobs_tx, jobs_rx) = mpsc::unbounded_channel::<Job>();
        let post = {
            let events_tx = events_tx.clone();
            move |event: UiEvent| {
                let _ = events_tx.send(event);
            }
        };
        let _worker = std::thread::spawn(move || {
            let runtime = tokio::runtime::Builder::new_current_thread()
                .enable_all()
                .build()
                .unwrap();
            runtime.block_on(async move {
                Worker::new(client, "teste".into(), post).run(jobs_rx).await
            });
        });

        jobs_tx
            .send(Job::Send { chat_id: -9_000_001, text: "oi".into(), attachments: Vec::new(), item_id: None })
            .unwrap();
        let started = events_rx.recv_timeout(Duration::from_secs(2)).unwrap();
        assert_eq!(
            started,
            UiEvent::StreamStarted {
                chat_id: -9_000_001,
                item_id: None,
                run_id: String::new(),
                text: "oi".into(),
            }
        );

        jobs_tx.send(Job::Open { chat_id: -9_000_002 }).unwrap();
        match events_rx.recv_timeout(Duration::from_millis(300)) {
            Ok(UiEvent::HistoryLoaded { chat_id: -9_000_002, .. }) => {}
            other => panic!("expected history for B while A streams, got {other:?}"),
        }

        drop(release_tx);
        drop(jobs_tx);
        let _ = std::fs::remove_dir_all(&dir);
        let _ = server;
    }
    mod session_reliability_tests {
        use super::super::*;
        use std::io::{BufRead, BufReader, Write};
        use std::os::unix::net::{UnixListener, UnixStream};
        use std::sync::atomic::AtomicBool;
        use std::sync::mpsc as std_mpsc;

        const A: i64 = -9_000_001;
        const B: i64 = -9_000_002;

        struct TestServer {
            dir: PathBuf,
            socket: PathBuf,
            stop: Arc<AtomicBool>,
            accept: Option<std::thread::JoinHandle<()>>,
            requests: Arc<Mutex<Vec<serde_json::Value>>>,
        }

        impl TestServer {
            fn start<F>(handler: F) -> Self
            where
                F: Fn(serde_json::Value, UnixStream) + Send + Sync + 'static,
            {
                static COUNTER: AtomicU64 = AtomicU64::new(0);
                let n = COUNTER.fetch_add(1, Ordering::Relaxed);
                let nonce = SystemTime::now()
                    .duration_since(std::time::UNIX_EPOCH)
                    .unwrap()
                    .as_nanos()
                    % 1_000_000;
                let dir = PathBuf::from(format!("/private/tmp/ar-t-{}-{n}-{nonce}", std::process::id()));
                fs::create_dir_all(&dir).unwrap();
                let socket = dir.join("a.sock");
                let listener = UnixListener::bind(&socket).unwrap();
                listener.set_nonblocking(true).unwrap();
                let stop = Arc::new(AtomicBool::new(false));
                let requests = Arc::new(Mutex::new(Vec::new()));
                let handler = Arc::new(handler);
                let accept = {
                    let stop = stop.clone();
                    let requests = requests.clone();
                    let handler = handler.clone();
                    std::thread::spawn(move || {
                        while !stop.load(Ordering::Relaxed) {
                            match listener.accept() {
                                Ok((stream, _)) => {
                                    let _ = stream.set_nonblocking(false);
                                    let mut reader = BufReader::new(stream.try_clone().unwrap());
                                    let mut line = String::new();
                                    if reader.read_line(&mut line).unwrap_or(0) == 0 {
                                        continue;
                                    }
                                    let Ok(request) =
                                        serde_json::from_str::<serde_json::Value>(&line)
                                    else {
                                        continue;
                                    };
                                    requests.lock().unwrap().push(request.clone());
                                    let handler = handler.clone();
                                    std::thread::spawn(move || handler(request, stream));
                                }
                                Err(error)
                                    if error.kind() == std::io::ErrorKind::WouldBlock =>
                                {
                                    std::thread::sleep(Duration::from_millis(3));
                                }
                                Err(_) => break,
                            }
                        }
                    })
                };
                Self { dir, socket, stop, accept: Some(accept), requests }
            }

            fn socket(&self) -> &Path {
                &self.socket
            }

            fn requests_of(&self, kind: &str) -> Vec<serde_json::Value> {
                self.requests
                    .lock()
                    .unwrap()
                    .iter()
                    .filter(|request| request["type"] == kind)
                    .cloned()
                    .collect()
            }

            fn count_requests(&self, kind: &str) -> usize {
                self.requests_of(kind).len()
            }
        }

        impl Drop for TestServer {
            fn drop(&mut self) {
                self.stop.store(true, Ordering::Relaxed);
                let _ = UnixStream::connect(&self.socket);
                if let Some(handle) = self.accept.take() {
                    let _ = handle.join();
                }
                let _ = fs::remove_dir_all(&self.dir);
            }
        }

        fn write_event(stream: &mut UnixStream, value: serde_json::Value) {
            let mut line = serde_json::to_string(&value).unwrap();
            line.push('\n');
            let _ = stream.write_all(line.as_bytes());
            let _ = stream.flush();
        }

        fn write_simple(stream: &mut UnixStream, msg_type: &str, body: Option<&str>) {
            let mut value = serde_json::json!({"type": msg_type});
            if let Some(body) = body {
                value["body"] = serde_json::Value::String(body.to_owned());
            }
            write_event(stream, value);
        }

        fn write_end(stream: &mut UnixStream) {
            write_event(stream, serde_json::json!({"type": "stream_end", "done": true}));
        }

        fn write_chunk(stream: &mut UnixStream, run_id: &str, seq: u64, text: &str) {
            write_event(
                stream,
                serde_json::json!({
                    "type": "stream_chunk",
                    "body": text,
                    "run_id": run_id,
                    "seq": seq,
                }),
            );
        }

        fn write_run_state(
            stream: &mut UnixStream,
            chat_id: i64,
            run_id: &str,
            state: &str,
            seq: u64,
        ) {
            let body = serde_json::json!({
                "run_id": run_id,
                "chat_id": chat_id,
                "state": state,
            })
            .to_string();
            write_event(
                stream,
                serde_json::json!({
                    "type": "run_state",
                    "body": body,
                    "run_id": run_id,
                    "seq": seq,
                }),
            );
        }

        fn spawn_worker(
            socket: &Path,
            timeouts: Timeouts,
        ) -> (UnboundedSender<Job>, std_mpsc::Receiver<UiEvent>) {
            let client = IpcClient::new(socket);
            let (events_tx, events_rx) = std_mpsc::channel();
            let (jobs_tx, jobs_rx) = mpsc::unbounded_channel();
            std::thread::spawn(move || {
                let runtime = tokio::runtime::Builder::new_current_thread()
                    .enable_all()
                    .build()
                    .unwrap();
                runtime.block_on(
                    Worker::with_timeouts(
                        client,
                        "teste".into(),
                        move |event| {
                            let _ = events_tx.send(event);
                        },
                        timeouts,
                    )
                    .run(jobs_rx),
                );
            });
            (jobs_tx, events_rx)
        }

        fn drain_until<F>(
            events: &std_mpsc::Receiver<UiEvent>,
            timeout: Duration,
            mut predicate: F,
        ) -> Vec<UiEvent>
        where
            F: FnMut(&UiEvent) -> bool,
        {
            let deadline = Instant::now() + timeout;
            let mut collected = Vec::new();
            loop {
                let left = deadline.saturating_duration_since(Instant::now());
                if left.is_zero() {
                    panic!("timeout waiting for event; collected {collected:?}");
                }
                let event = events.recv_timeout(left).expect("event before timeout");
                let done = predicate(&event);
                collected.push(event);
                if done {
                    return collected;
                }
            }
        }

        fn stream_chunk_text(events: &[UiEvent], chat_id: i64) -> String {
            events
                .iter()
                .filter_map(|event| match event {
                    UiEvent::StreamChunk { chat_id: chat, text, .. } if *chat == chat_id => {
                        Some(text.as_str())
                    }
                    UiEvent::StreamMessage { chat_id: chat, text, .. } if *chat == chat_id => {
                        Some(text.as_str())
                    }
                    _ => None,
                })
                .collect()
        }

        #[test]
        fn two_sessions_progress_and_cancel_b_keeps_a() {
            let (a_release_tx, a_release_rx) = std_mpsc::channel::<()>();
            let (b_cancel_tx, b_cancel_rx) = std_mpsc::channel::<()>();
            let a_release_rx = Arc::new(Mutex::new(a_release_rx));
            let b_cancel_rx = Arc::new(Mutex::new(b_cancel_rx));
            let server = TestServer::start(move |request, mut stream| {
                match request["type"].as_str().unwrap_or_default() {
                    "send" => {
                        let chat = request["chat_id"].as_i64().unwrap_or(0);
                        if chat == A {
                            write_chunk(&mut stream, "run-a", 1, "A1");
                            let _ = a_release_rx.lock().unwrap().recv();
                            // Foreign event from another generation must be ignored.
                            write_chunk(&mut stream, "run-b", 2, "LEAK");
                            write_chunk(&mut stream, "run-a", 2, "A2");
                            write_run_state(&mut stream, A, "run-a", "completed", 3);
                            write_end(&mut stream);
                        } else if chat == B {
                            write_chunk(&mut stream, "run-b", 1, "B1");
                            let _ = b_cancel_rx.lock().unwrap().recv();
                            write_run_state(&mut stream, B, "run-b", "cancelled", 2);
                            write_end(&mut stream);
                        }
                    }
                    "run_cancel" => {
                        let _ = b_cancel_tx.send(());
                        write_simple(&mut stream, "message", Some("Cancelamento solicitado."));
                        write_end(&mut stream);
                    }
                    "history" => {
                        write_simple(&mut stream, "history", Some("[]"));
                        write_end(&mut stream);
                    }
                    _ => write_end(&mut stream),
                }
            });
            let (jobs, events) = spawn_worker(server.socket(), Timeouts::default());

            jobs.send(Job::Send {
                chat_id: A,
                text: "primeiro".into(),
                attachments: Vec::new(),
                item_id: Some(1),
            })
            .unwrap();
            let started_a = drain_until(&events, Duration::from_secs(2), |event| {
                matches!(event, UiEvent::StreamStarted { chat_id, .. } if *chat_id == A)
            });
            assert!(started_a
                .iter()
                .any(|event| matches!(event, UiEvent::StreamStarted { chat_id, .. } if *chat_id == A)));

            jobs.send(Job::Send {
                chat_id: B,
                text: "segundo".into(),
                attachments: Vec::new(),
                item_id: Some(2),
            })
            .unwrap();
            let before_cancel = drain_until(&events, Duration::from_secs(2), |event| {
                matches!(event, UiEvent::StreamStarted { chat_id, .. } if *chat_id == B)
            });
            assert!(before_cancel
                .iter()
                .any(|event| matches!(event, UiEvent::StreamStarted { chat_id, .. } if *chat_id == B)));

            jobs.send(Job::Cancel {
                chat_id: B,
                run_id: Some("run-b".into()),
                item_id: Some(2),
            })
            .unwrap();
            let cancelled = drain_until(&events, Duration::from_secs(2), |event| {
                matches!(event, UiEvent::StreamCancelled { chat_id, .. } if *chat_id == B)
            });
            let b_text = stream_chunk_text(&cancelled, B);
            assert!(
                b_text.contains("B1"),
                "B progressed while A was still streaming: {b_text}"
            );
            assert!(!cancelled
                .iter()
                .any(|event| matches!(event, UiEvent::StreamCancelled { chat_id, .. } if *chat_id == A)));
            let cancels = server.requests_of("run_cancel");
            assert_eq!(cancels.len(), 1);
            assert_eq!(cancels[0]["chat_id"], B);
            assert_eq!(cancels[0]["run_id"], "run-b");

            a_release_tx.send(()).unwrap();
            let a_events = drain_until(&events, Duration::from_secs(2), |event| {
                matches!(event, UiEvent::StreamDone { chat_id, .. } if *chat_id == A)
            });
            let text = stream_chunk_text(&a_events, A);
            assert!(text.contains("A2"), "A keeps progressing after B cancel: {text}");
            assert!(!text.contains("LEAK"), "foreign run events are dropped: {text}");
            assert!(!a_events
                .iter()
                .any(|event| matches!(event, UiEvent::StreamCancelled { chat_id, .. } if *chat_id == A)));
            assert_eq!(server.count_requests("send"), 2);
            drop(jobs);
        }

        #[test]
        fn cancel_request_timeout_queries_state_and_does_not_declare_cancel() {
            let (hold_tx, hold_rx) = std_mpsc::channel::<()>();
            let hold_rx = Arc::new(Mutex::new(hold_rx));
            let server = TestServer::start(move |request, mut stream| {
                match request["type"].as_str().unwrap_or_default() {
                    "send" => {
                        write_chunk(&mut stream, "run-b", 1, "x");
                        let _ = hold_rx.lock().unwrap().recv();
                    }
                    "run_cancel" => {
                        std::thread::sleep(Duration::from_millis(250));
                        write_simple(&mut stream, "message", Some("Cancelamento solicitado."));
                        write_end(&mut stream);
                    }
                    "run_list" => {
                        let body = serde_json::json!([{
                            "run_id": "run-b",
                            "chat_id": B,
                            "state": "running",
                            "last_seq": 1,
                        }])
                        .to_string();
                        write_simple(&mut stream, "run_list", Some(&body));
                        write_end(&mut stream);
                    }
                    _ => write_end(&mut stream),
                }
            });
            let timeouts = Timeouts {
                request: Duration::from_millis(300),
                cancel: Duration::from_millis(80),
            };
            let (jobs, events) = spawn_worker(server.socket(), timeouts);
            jobs.send(Job::Send {
                chat_id: B,
                text: "oi".into(),
                attachments: Vec::new(),
                item_id: Some(1),
            })
            .unwrap();
            drain_until(&events, Duration::from_secs(2), |event| {
                matches!(event, UiEvent::StreamStarted { chat_id, .. } if *chat_id == B)
            });
            jobs.send(Job::Cancel {
                chat_id: B,
                run_id: Some("run-b".into()),
                item_id: Some(1),
            })
            .unwrap();
            let events_after = drain_until(&events, Duration::from_secs(2), |event| {
                matches!(event, UiEvent::CancelUnconfirmed { chat_id, .. } if *chat_id == B)
            });
            assert!(!events_after
                .iter()
                .any(|event| matches!(event, UiEvent::StreamCancelled { .. })));
            let lists = server.requests_of("run_list");
            assert!(!lists.is_empty(), "state was queried after the cancel timeout");
            assert_eq!(lists[0]["chat_id"], B);
            let deadline = Instant::now() + Duration::from_millis(250);
            while Instant::now() < deadline {
                let left = deadline.saturating_duration_since(Instant::now());
                if let Ok(event) = events.recv_timeout(left) {
                    assert!(
                        !matches!(event, UiEvent::StreamCancelled { .. }),
                        "without terminal confirmation no cancellation is declared: {event:?}"
                    );
                }
            }
            drop(hold_tx);
            drop(jobs);
        }

        #[test]
        fn cancel_of_finished_run_queries_state_and_does_not_declare_cancel() {
            let server = TestServer::start(move |request, mut stream| {
                match request["type"].as_str().unwrap_or_default() {
                    "run_cancel" => {
                        write_simple(&mut stream, "message", Some("Nenhuma execução ativa."));
                        write_end(&mut stream);
                    }
                    "run_list" => {
                        let body = serde_json::json!([{
                            "run_id": "run-old",
                            "chat_id": A,
                            "state": "completed",
                            "last_seq": 4,
                        }])
                        .to_string();
                        write_simple(&mut stream, "run_list", Some(&body));
                        write_end(&mut stream);
                    }
                    _ => write_end(&mut stream),
                }
            });
            let (jobs, events) = spawn_worker(server.socket(), Timeouts::default());
            jobs.send(Job::Cancel {
                chat_id: A,
                run_id: Some("run-old".into()),
                item_id: Some(1),
            })
            .unwrap();
            let collected = drain_until(&events, Duration::from_secs(2), |event| {
                matches!(event, UiEvent::CancelUnconfirmed { chat_id, .. } if *chat_id == A)
            });
            assert!(!collected
                .iter()
                .any(|event| matches!(event, UiEvent::StreamCancelled { .. })));
            assert_eq!(server.count_requests("run_cancel"), 1);
            assert_eq!(server.count_requests("run_list"), 1);
            drop(jobs);
        }

        #[test]
        fn reconnect_boot_lists_and_attaches_from_last_seen_sequence_without_new_send() {
            let attach_after_seq = Arc::new(Mutex::new(None::<u64>));
            let attach_after_seq_handler = attach_after_seq.clone();
            let server = TestServer::start(move |request, mut stream| {
                match request["type"].as_str().unwrap_or_default() {
                    "send" => {
                        write_chunk(&mut stream, "run-a", 1, "primeiro");
                        // Simulate the client connection dropping mid-run.
                    }
                    "sessions" => {
                        let body = serde_json::json!([{
                            "chat_id": A,
                            "name": "A",
                            "message_count": 2,
                        }])
                        .to_string();
                        write_simple(&mut stream, "sessions", Some(&body));
                        write_end(&mut stream);
                    }
                    "run_list" => {
                        let body = serde_json::json!([{
                            "run_id": "run-a",
                            "chat_id": A,
                            "state": "running",
                            "last_seq": 1,
                        }])
                        .to_string();
                        write_simple(&mut stream, "run_list", Some(&body));
                        write_end(&mut stream);
                    }
                    "run_attach" => {
                        *attach_after_seq_handler.lock().unwrap() = request["after_seq"].as_u64();
                        // Duplicate seq 1 must be ignored; seq 2 is the missing progress.
                        write_chunk(&mut stream, "run-a", 1, "dup");
                        write_chunk(&mut stream, "run-a", 2, "novo");
                        write_run_state(&mut stream, A, "run-a", "completed", 3);
                        write_end(&mut stream);
                    }
                    _ => write_end(&mut stream),
                }
            });
            let (jobs, events) = spawn_worker(server.socket(), Timeouts::default());
            jobs.send(Job::Send {
                chat_id: A,
                text: "oi".into(),
                attachments: Vec::new(),
                item_id: Some(1),
            })
            .unwrap();
            drain_until(&events, Duration::from_secs(2), |event| {
                matches!(event, UiEvent::StreamFailed { chat_id, .. } if *chat_id == A)
            });

            jobs.send(Job::Boot).unwrap();
            let collected = drain_until(&events, Duration::from_secs(2), |event| {
                matches!(event, UiEvent::StreamDone { chat_id, .. } if *chat_id == A)
            });
            assert!(collected.iter().any(|event| matches!(
                event,
                UiEvent::StreamResumed { chat_id, seq, run_id, .. }
                    if *chat_id == A && *seq == 1 && run_id == "run-a"
            )), "attach resumes from the last seen sequence: {collected:?}");
            let text = stream_chunk_text(&collected, A);
            assert!(text.contains("novo"), "missing progress recovered: {text}");
            assert!(!text.contains("dup"), "duplicate replayed event is dropped: {text}");
            assert_eq!(server.count_requests("run_attach"), 1);
            assert_eq!(server.count_requests("send"), 1, "no new execution is started");
            assert_eq!(*attach_after_seq.lock().unwrap(), Some(1));
            drop(jobs);
        }

        #[test]
        fn reattach_gap_is_visible_and_refreshes_history_without_new_send() {
            let server = TestServer::start(move |request, mut stream| {
                match request["type"].as_str().unwrap_or_default() {
                    "sessions" => {
                        let body = serde_json::json!([{
                            "chat_id": A,
                            "name": "A",
                            "message_count": 2,
                        }])
                        .to_string();
                        write_simple(&mut stream, "sessions", Some(&body));
                        write_end(&mut stream);
                    }
                    "run_list" => {
                        let body = serde_json::json!([{
                            "run_id": "run-gap",
                            "chat_id": A,
                            "state": "running",
                            "last_seq": 2,
                        }])
                        .to_string();
                        write_simple(&mut stream, "run_list", Some(&body));
                        write_end(&mut stream);
                    }
                    "run_attach" => {
                        write_event(
                            &mut stream,
                            serde_json::json!({
                                "type": "run_gap",
                                "body": "{\"dropped\":2}",
                                "run_id": "run-gap",
                            }),
                        );
                        write_chunk(&mut stream, "run-gap", 3, "depois");
                        write_run_state(&mut stream, A, "run-gap", "completed", 4);
                        write_end(&mut stream);
                    }
                    "history" => {
                        let body = serde_json::json!([
                            {"sender": "user", "text": "oi"},
                            {"sender": "assistant", "text": "parcial"},
                        ])
                        .to_string();
                        write_simple(&mut stream, "history", Some(&body));
                        write_end(&mut stream);
                    }
                    _ => write_end(&mut stream),
                }
            });
            let (jobs, events) = spawn_worker(server.socket(), Timeouts::default());
            jobs.send(Job::Boot).unwrap();
            let collected = drain_until(&events, Duration::from_secs(2), |event| {
                matches!(event, UiEvent::StreamDone { chat_id, .. } if *chat_id == A)
            });
            assert!(collected.iter().any(|event| matches!(
                event,
                UiEvent::StreamGap { chat_id, dropped, .. } if *chat_id == A && *dropped == 2
            )));
            assert!(collected.iter().any(|event| matches!(
                event,
                UiEvent::HistoryLoaded { chat_id, rows } if *chat_id == A && rows.len() == 2
            )));
            let text = stream_chunk_text(&collected, A);
            assert!(text.contains("depois"), "{text}");
            assert_eq!(server.count_requests("run_attach"), 1);
            assert_eq!(server.count_requests("history"), 1, "gap refreshes history");
            assert_eq!(server.count_requests("send"), 0, "gap never starts a new run");
            drop(jobs);
        }
        #[test]
        fn cancel_timeout_confirms_only_after_state_reports_cancelled() {
            let (hold_tx, hold_rx) = std_mpsc::channel::<()>();
            let hold_rx = Arc::new(Mutex::new(hold_rx));
            let server = TestServer::start(move |request, mut stream| {
                match request["type"].as_str().unwrap_or_default() {
                    "send" => {
                        write_chunk(&mut stream, "run-b", 1, "x");
                        let _ = hold_rx.lock().unwrap().recv();
                    }
                    "run_cancel" => {
                        std::thread::sleep(Duration::from_millis(250));
                        write_simple(&mut stream, "message", Some("Cancelamento solicitado."));
                        write_end(&mut stream);
                    }
                    "run_list" => {
                        let body = serde_json::json!([{
                            "run_id": "run-b",
                            "chat_id": B,
                            "state": "cancelled",
                            "last_seq": 1,
                        }])
                        .to_string();
                        write_simple(&mut stream, "run_list", Some(&body));
                        write_end(&mut stream);
                    }
                    _ => write_end(&mut stream),
                }
            });
            let timeouts = Timeouts {
                request: Duration::from_millis(300),
                cancel: Duration::from_millis(80),
            };
            let (jobs, events) = spawn_worker(server.socket(), timeouts);
            jobs.send(Job::Send {
                chat_id: B,
                text: "oi".into(),
                attachments: Vec::new(),
                item_id: Some(1),
            })
            .unwrap();
            drain_until(&events, Duration::from_secs(2), |event| {
                matches!(event, UiEvent::StreamStarted { chat_id, .. } if *chat_id == B)
            });
            jobs.send(Job::Cancel {
                chat_id: B,
                run_id: Some("run-b".into()),
                item_id: Some(1),
            })
            .unwrap();
            let collected = drain_until(&events, Duration::from_secs(2), |event| {
                matches!(event, UiEvent::StreamCancelled { chat_id, run_id, .. }
                    if *chat_id == B && run_id == "run-b")
            });
            assert!(collected.iter().any(|event| matches!(
                event,
                UiEvent::StreamCancelled { item_id: Some(1), .. }
            )));
            assert_eq!(server.count_requests("run_list"), 1);
            drop(hold_tx);
            drop(jobs);
        }

    }

    #[test]
    fn rfc3339_timestamps_parse_in_order() {
        let earlier = parse_rfc3339_seconds("2026-12-16T12:00:00Z").expect("timestamp");
        let later = parse_rfc3339_seconds("2026-12-16T12:00:01.574Z").expect("timestamp");
        assert!(earlier < later);
        assert_eq!(parse_rfc3339_seconds("not-a-date"), None);
        assert_eq!(parse_rfc3339_seconds(""), None);
    }

    #[test]
    fn attachment_media_types_classify_images_and_documents() {
        assert_eq!(image_media_type(Path::new("/tmp/foto.PNG")), Some("image/png"));
        assert_eq!(image_media_type(Path::new("/tmp/foto.jpeg")), Some("image/jpeg"));
        assert_eq!(image_media_type(Path::new("/tmp/anim.gif")), Some("image/gif"));
        assert_eq!(image_media_type(Path::new("/tmp/img.webp")), Some("image/webp"));
        assert_eq!(image_media_type(Path::new("/tmp/doc.pdf")), None);
        assert_eq!(image_media_type(Path::new("/tmp/notes.md")), None);
    }

    #[test]
    fn prepare_attachments_separates_images_from_documents_for_local_socket() {
        let dir = TempDir::new("attach-kind");
        let image = dir.path("foto.png");
        let doc = dir.path("doc.pdf");
        fs::write(&image, b"png-bytes").unwrap();
        fs::write(&doc, b"pdf-bytes").unwrap();
        let client = IpcClient::new(dir.path("local.sock"));
        let runtime = tokio::runtime::Builder::new_current_thread()
            .enable_all()
            .build()
            .expect("tokio runtime");
        let (images, attachments) = runtime
            .block_on(prepare_attachments(&client, &[image.clone(), doc.clone()]))
            .expect("prepare attachments");
        assert_eq!(images.len(), 1);
        assert_eq!(images[0].media_type, "image/png");
        assert_eq!(images[0].path.as_deref(), Some(image.display().to_string().as_str()));
        assert_eq!(attachments.len(), 1);
        assert_eq!(attachments[0].name.as_deref(), Some("doc.pdf"));
        assert_eq!(attachments[0].path, doc.display().to_string());
    }
}
