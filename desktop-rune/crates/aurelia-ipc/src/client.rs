use std::path::{Path, PathBuf};
use std::time::{Duration, Instant};

use base64::Engine;
use tokio::io::{AsyncBufReadExt, AsyncWriteExt, BufReader};
use tokio::net::unix::{OwnedReadHalf, OwnedWriteHalf};
use tokio::net::UnixStream;
use tokio::time::timeout;

use crate::error::IpcError;
use crate::types::{
    IpcEvent, IpcMessage, UploadStartedPayload, EVENT_ERROR, EVENT_STREAM_END, EVENT_UPLOAD_ACK,
    EVENT_UPLOAD_COMPLETED, EVENT_UPLOAD_STARTED, MAX_ATTACHMENT_BYTES, UPLOAD_CHUNK_BYTES,
};

/// Maximum size accepted for a single daemon event line.
///
/// The TUI uses a 64 KiB scanner, but `get-session-history` payloads can reach
/// 256 KiB, so the desktop client allows a comfortable margin.
pub const MAX_EVENT_LINE_BYTES: usize = 1024 * 1024;

/// Default timeout for connecting to the daemon.
pub const DEFAULT_DIAL_TIMEOUT: Duration = Duration::from_secs(5);

fn default_path_for_os(home: &Path, macos: bool) -> PathBuf {
    if macos {
        // macOS clients always connect to the persistent NAS tunnel socket.
        // The path stays under the ~104-byte sun_path limit (64 bytes for a
        // typical home) and survives Caches cleanup.
        return home.join("Library/Application Support/Aurelia/nas.sock");
    }
    let root = home.join(".aurelia");
    if root.join("nas-tunnel.enabled").exists() {
        root.join("nas.sock")
    } else {
        root.join("aurelia.sock")
    }
}

fn default_path_in(home: &Path) -> PathBuf {
    default_path_for_os(home, cfg!(target_os = "macos"))
}

/// A thin client for the Aurelia daemon's Unix-socket IPC.
#[derive(Debug, Clone)]
pub struct IpcClient {
    socket_path: PathBuf,
    dial_timeout: Duration,
}

impl IpcClient {
    pub fn new(socket_path: impl Into<PathBuf>) -> Self {
        Self {
            socket_path: socket_path.into(),
            dial_timeout: DEFAULT_DIAL_TIMEOUT,
        }
    }

    pub fn with_timeout(socket_path: impl Into<PathBuf>, dial_timeout: Duration) -> Self {
        Self {
            socket_path: socket_path.into(),
            dial_timeout,
        }
    }

    /// Resolves the daemon socket path using `$HOME`.
    ///
    /// Resolution order:
    /// 1. `AURELIA_IPC_SOCKET` for an explicit path (tests, custom setups).
    /// 2. On macOS: `~/Library/Application Support/Aurelia/nas.sock` (NAS tunnel).
    /// 3. Off macOS: `~/.aurelia/nas.sock` when the NAS tunnel marker
    ///    `~/.aurelia/nas-tunnel.enabled` exists, else
    ///    `~/.aurelia/aurelia.sock` for a local daemon.
    pub fn default_path() -> Result<PathBuf, IpcError> {
        if let Some(path) = std::env::var_os("AURELIA_IPC_SOCKET") {
            return Ok(PathBuf::from(path));
        }
        let home = std::env::var_os("HOME").ok_or(IpcError::NoHome)?;
        Ok(default_path_in(Path::new(&home)))
    }

    pub fn socket_path(&self) -> &Path {
        &self.socket_path
    }

    /// Opens a new connection and validates that the socket is reachable.
    pub async fn connect(&self) -> Result<UnixStream, IpcError> {
        let path = self.socket_path.display().to_string();
        let result = timeout(self.dial_timeout, UnixStream::connect(&self.socket_path))
            .await
            .map_err(|_| IpcError::Connect {
                path: path.clone(),
                source: std::io::Error::new(
                    std::io::ErrorKind::TimedOut,
                    "tempo de conexão esgotado",
                ),
            })?;

        result.map_err(|source| IpcError::Connect { path, source })
    }

    /// Connects and immediately disconnects. Returns the observed latency.
    pub async fn ping(&self) -> Result<Duration, IpcError> {
        let started = Instant::now();
        let stream = self.connect().await?;
        drop(stream);
        Ok(started.elapsed())
    }

    /// Sends one request and returns a stream of events for that connection.
    pub async fn send(&self, message: &IpcMessage) -> Result<EventStream, IpcError> {
        let mut stream = self.connect().await?;
        let mut data = serde_json::to_vec(message)?;
        data.push(b'\n');
        stream.write_all(&data).await?;
        stream.flush().await?;
        Ok(EventStream {
            reader: BufReader::new(stream),
        })
    }

    /// Sends one request and collects every event until the terminal event.
    ///
    /// Returns an error when the daemon emits an `error` event.
    pub async fn request(&self, message: &IpcMessage) -> Result<Vec<IpcEvent>, IpcError> {
        let mut stream = self.send(message).await?;
        let mut events = Vec::new();

        while let Some(event) = stream.next().await? {
            let is_error = event.msg_type == EVENT_ERROR;
            let is_end = event.msg_type == EVENT_STREAM_END;
            events.push(event);

            if is_error {
                let message = events
                    .last()
                    .map(|event| event.error.clone())
                    .unwrap_or_default();
                return Err(IpcError::Server(message));
            }
            if is_end {
                break;
            }
        }

        Ok(events)
    }

    /// Returns true when the client is connected through the NAS tunnel.
    pub fn uses_nas_socket(&self) -> bool {
        self.socket_path
            .file_name()
            .is_some_and(|name| name == "nas.sock")
    }

    /// Uploads a file in chunks and returns the daemon upload id.
    pub async fn upload_file(
        &self,
        name: &str,
        kind: &str,
        media_type: &str,
        path: &Path,
    ) -> Result<String, IpcError> {
        let data = tokio::fs::read(path).await?;
        if data.is_empty() {
            return Err(IpcError::Server("o anexo está vazio".to_owned()));
        }
        if data.len() > MAX_ATTACHMENT_BYTES {
            return Err(IpcError::Server(format!(
                "o anexo excede {} bytes",
                MAX_ATTACHMENT_BYTES
            )));
        }

        let nonce = std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .map(|duration| duration.as_nanos())
            .unwrap_or(0);
        let request_base = format!("upload-{}-{nonce}", std::process::id());
        let stream = self.connect().await?;
        let (read_half, mut write_half) = stream.into_split();
        let mut reader = BufReader::new(read_half);

        let begin = IpcMessage::upload_begin(
            name,
            kind,
            media_type,
            data.len() as i64,
            format!("{request_base}-begin"),
        );
        write_message(&mut write_half, &begin).await?;
        let started = read_until(&mut reader, EVENT_UPLOAD_STARTED).await?;
        let started: UploadStartedPayload = serde_json::from_str(&started.body)?;

        for (index, chunk) in data.chunks(UPLOAD_CHUNK_BYTES).enumerate() {
            let encoded = base64::engine::general_purpose::STANDARD.encode(chunk);
            let message = IpcMessage::upload_chunk(
                &started.upload_id,
                (index + 1) as u32,
                encoded,
                format!("{request_base}-chunk-{index}"),
            );
            write_message(&mut write_half, &message).await?;
            read_until(&mut reader, EVENT_UPLOAD_ACK).await?;
        }

        let end = IpcMessage::upload_end(&started.upload_id, format!("{request_base}-end"));
        write_message(&mut write_half, &end).await?;
        read_until(&mut reader, EVENT_UPLOAD_COMPLETED).await?;
        Ok(started.upload_id)
    }
}

async fn write_message(
    writer: &mut OwnedWriteHalf,
    message: &IpcMessage,
) -> Result<(), IpcError> {
    let mut data = serde_json::to_vec(message)?;
    data.push(b'\n');
    writer.write_all(&data).await?;
    writer.flush().await?;
    Ok(())
}

async fn read_until(
    reader: &mut BufReader<OwnedReadHalf>,
    wanted: &str,
) -> Result<IpcEvent, IpcError> {
    loop {
        let mut line = String::new();
        let read = reader.read_line(&mut line).await?;
        if read == 0 {
            return Err(IpcError::Server(
                "a conexão com o daemon foi encerrada".to_owned(),
            ));
        }
        if line.len() > MAX_EVENT_LINE_BYTES {
            return Err(IpcError::LineTooLarge {
                limit: MAX_EVENT_LINE_BYTES,
                actual: line.len(),
            });
        }
        let event: IpcEvent = serde_json::from_str(line.trim_end())?;
        if event.msg_type == EVENT_ERROR {
            return Err(IpcError::Server(event.error));
        }
        if event.msg_type == wanted {
            return Ok(event);
        }
    }
}

/// Event reader for a single request/response connection.
pub struct EventStream {
    reader: BufReader<UnixStream>,
}

impl EventStream {
    /// Reads the next event. Returns `None` when the daemon closes the socket.
    pub async fn next(&mut self) -> Result<Option<IpcEvent>, IpcError> {
        loop {
            let mut buffer = Vec::new();
            let read = self.reader.read_until(b'\n', &mut buffer).await?;
            if read == 0 {
                return Ok(None);
            }
            if buffer.len() > MAX_EVENT_LINE_BYTES {
                return Err(IpcError::LineTooLarge {
                    limit: MAX_EVENT_LINE_BYTES,
                    actual: buffer.len(),
                });
            }

            let end = if buffer.last() == Some(&b'\n') {
                buffer.len() - 1
            } else {
                buffer.len()
            };
            if end == 0 || buffer[..end].iter().all(|byte| byte.is_ascii_whitespace()) {
                continue;
            }

            return Ok(Some(serde_json::from_slice(&buffer[..end])?));
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::types::{IpcMessage, EVENT_ACK, EVENT_SESSIONS};
    use std::fs;
    use tokio::io::{AsyncBufReadExt, AsyncWriteExt, BufReader};
    use tokio::net::UnixListener;

    #[test]
    fn default_path_on_macos_uses_application_support_nas_socket() {
        let home = Path::new("/Users/example");
        let path = default_path_for_os(home, true);
        assert_eq!(
            path,
            home.join("Library/Application Support/Aurelia/nas.sock")
        );
        assert!(path.as_os_str().len() < 104);
    }

    #[test]
    fn default_path_off_macos_preserves_tunnel_marker_selection() {
        let dir = tempfile::tempdir().unwrap();
        let root = dir.path().join(".aurelia");
        fs::create_dir_all(&root).unwrap();

        assert_eq!(default_path_for_os(dir.path(), false), root.join("aurelia.sock"));

        fs::write(root.join("nas-tunnel.enabled"), b"").unwrap();
        assert_eq!(default_path_for_os(dir.path(), false), root.join("nas.sock"));
    }

    #[test]
    fn default_path_in_uses_platform_convention() {
        let dir = tempfile::tempdir().unwrap();
        let expected = if cfg!(target_os = "macos") {
            dir.path().join("Library/Application Support/Aurelia/nas.sock")
        } else {
            dir.path().join(".aurelia/aurelia.sock")
        };
        assert_eq!(default_path_in(dir.path()), expected);
    }


    #[tokio::test]
    async fn upload_file_chunks_and_references_upload_id() {
        let dir = tempfile::tempdir().unwrap();
        let socket_path = dir.path().join("aurelia.sock");
        let listener = UnixListener::bind(&socket_path).unwrap();

        let server = tokio::spawn(async move {
            let (connection, _) = listener.accept().await.unwrap();
            let (read_half, mut write_half) = connection.into_split();
            let mut reader = BufReader::new(read_half);
            let mut chunks = 0u32;
            loop {
                let mut line = String::new();
                if reader.read_line(&mut line).await.unwrap() == 0 {
                    break;
                }
                let request: serde_json::Value = serde_json::from_str(&line).unwrap();
                match request["type"].as_str().unwrap() {
                    "upload_begin" => {
                        let event = serde_json::json!({
                            "type": "upload_started",
                            "body": "{\"upload_id\":\"u1\",\"chunk_size\":32768}"
                        });
                        write_half
                            .write_all(format!("{event}\n").as_bytes())
                            .await
                            .unwrap();
                    }
                    "upload_chunk" => {
                        chunks += 1;
                        let seq = request["seq"].as_u64().unwrap();
                        let event = serde_json::json!({
                            "type": "upload_ack",
                            "body": format!("{{\"upload_id\":\"u1\",\"seq\":{seq}}}")
                        });
                        write_half
                            .write_all(format!("{event}\n").as_bytes())
                            .await
                            .unwrap();
                    }
                    "upload_end" => {
                        assert_eq!(chunks, 2);
                        let event = serde_json::json!({
                            "type": "upload_completed",
                            "body": "{\"upload_id\":\"u1\",\"size\":40000}"
                        });
                        write_half
                            .write_all(format!("{event}\n").as_bytes())
                            .await
                            .unwrap();
                        break;
                    }
                    other => panic!("unexpected message {other}"),
                }
            }
        });

        let payload = dir.path().join("payload.txt");
        fs::write(&payload, vec![7u8; 40_000]).unwrap();
        let client = IpcClient::new(&socket_path);
        let upload_id = client
            .upload_file("payload.txt", "document", "text/plain", &payload)
            .await
            .unwrap();
        assert_eq!(upload_id, "u1");
        server.await.unwrap();
    }

    #[tokio::test]
    async fn request_reads_events_until_stream_end() {
        let dir = tempfile::tempdir().unwrap();
        let socket_path = dir.path().join("aurelia.sock");
        let listener = UnixListener::bind(&socket_path).unwrap();

        let server = tokio::spawn(async move {
            let (connection, _) = listener.accept().await.unwrap();
            let mut reader = BufReader::new(connection);
            let mut line = String::new();
            reader.read_line(&mut line).await.unwrap();

            let request: serde_json::Value = serde_json::from_str(&line).unwrap();
            assert_eq!(request["type"].as_str(), Some("sessions"));

            let mut connection = reader.into_inner();
            connection
                .write_all(b"{\"type\":\"ack\"}\n")
                .await
                .unwrap();
            connection
                .write_all(b"{\"type\":\"sessions\",\"body\":\"[]\"}\n")
                .await
                .unwrap();
            connection
                .write_all(b"{\"type\":\"stream_end\",\"done\":true}\n")
                .await
                .unwrap();
        });

        let client = IpcClient::new(&socket_path);
        let events = client
            .request(&IpcMessage::sessions("test-request"))
            .await
            .unwrap();

        assert_eq!(events.len(), 3);
        assert_eq!(events[0].msg_type, EVENT_ACK);
        assert_eq!(events[1].msg_type, EVENT_SESSIONS);
        assert_eq!(events[1].body, "[]");
        assert!(events[2].done);

        server.await.unwrap();
    }

    #[tokio::test]
    async fn request_surfaces_server_errors() {
        let dir = tempfile::tempdir().unwrap();
        let socket_path = dir.path().join("aurelia.sock");
        let listener = UnixListener::bind(&socket_path).unwrap();

        let server = tokio::spawn(async move {
            let (mut connection, _) = listener.accept().await.unwrap();
            let mut line = String::new();
            BufReader::new(&mut connection)
                .read_line(&mut line)
                .await
                .unwrap();
            connection
                .write_all(b"{\"type\":\"error\",\"error\":\"boom\"}\n")
                .await
                .unwrap();
        });

        let client = IpcClient::new(&socket_path);
        let error = client
            .request(&IpcMessage::sessions("test-request"))
            .await
            .unwrap_err();

        assert!(error.to_string().contains("boom"));
        server.await.unwrap();
    }
}
