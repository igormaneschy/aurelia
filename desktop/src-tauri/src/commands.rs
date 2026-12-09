use aurelia_ipc::{
    FileChunkPayload, FileEndPayload, FileStartPayload, GeneratedFile, HistoryMessage, IpcAttachment,
    IpcClient, IpcEvent, IpcImage, IpcMessage, ProgressPayload, ProjectStatePayload, RunInfo,
    RunStatePayload, SessionInfo, TuiModelEntry, EVENT_ACK, EVENT_COMMAND_RESULT, EVENT_ERROR, EVENT_FILE,
    EVENT_FILE_CHUNK,
    EVENT_FILE_END, EVENT_FILE_LIST, EVENT_FILE_START, EVENT_HISTORY, EVENT_MESSAGE, EVENT_MODELS, EVENT_PROGRESS,
    EVENT_PROJECT_STATE, EVENT_RUN_LIST, EVENT_RUN_STATE, EVENT_SESSIONS, EVENT_SESSION_CREATED,
    EVENT_SESSION_OPENED, EVENT_SESSION_RENAMED, EVENT_STREAM_CHUNK, EVENT_STREAM_END,
};
use base64::Engine;
use std::path::Path;

use serde::{Deserialize, Serialize};
use tokio::io::AsyncWriteExt;
use tauri::{AppHandle, Emitter, Manager, State};
use tokio_util::sync::CancellationToken;

use crate::state::{AppState, RunState};

/// Tauri event used to stream assistant output to the frontend.
const STREAM_EVENT: &str = "aurelia://stream";

#[derive(Debug, Serialize)]
pub struct DaemonStatus {
    pub online: bool,
    pub socket_path: String,
    pub latency_ms: Option<u64>,
    pub error: Option<String>,
}

#[derive(Debug, Clone, Serialize)]
#[serde(tag = "kind", rename_all = "lowercase")]
enum StreamPayload {
    Chunk {
        chat_id: i64,
        text: String,
    },
    Message {
        chat_id: i64,
        text: String,
    },
    Progress {
        chat_id: i64,
        progress: ProgressPayload,
    },
    Done {
        chat_id: i64,
    },
    Cancelled {
        chat_id: i64,
    },
    Error {
        chat_id: i64,
        message: String,
    },
    File {
        chat_id: i64,
        file: GeneratedFile,
    },
}

fn parse_event_body<T: serde::de::DeserializeOwned>(
    events: &[IpcEvent],
    event_type: &str,
) -> Result<T, String> {
    let event = events
        .iter()
        .find(|event| event.msg_type == event_type)
        .ok_or_else(|| format!("o daemon não retornou o evento {event_type}"))?;

    serde_json::from_str(&event.body)
        .map_err(|error| format!("resposta {event_type} inválida: {error}"))
}

#[tauri::command(rename_all = "snake_case")]
pub async fn daemon_status(state: State<'_, AppState>) -> Result<DaemonStatus, String> {
    let socket_path = state.client.socket_path().display().to_string();
    let result = state.client.ping().await;

    let status = match result {
        Ok(latency) => DaemonStatus {
            online: true,
            socket_path,
            latency_ms: Some(latency.as_millis() as u64),
            error: None,
        },
        Err(error) => DaemonStatus {
            online: false,
            socket_path,
            latency_ms: None,
            error: Some(error.to_string()),
        },
    };
    Ok(status)
}

#[tauri::command(rename_all = "snake_case")]
pub async fn list_sessions(state: State<'_, AppState>) -> Result<Vec<SessionInfo>, String> {
    let request_id = state.next_request_id();
    let events = state
        .client
        .request(&IpcMessage::sessions(request_id))
        .await
        .map_err(|error| error.to_string())?;

    parse_event_body(&events, EVENT_SESSIONS)
}

#[tauri::command(rename_all = "snake_case")]
pub async fn create_session(
    state: State<'_, AppState>,
    name: String,
) -> Result<SessionInfo, String> {
    let request_id = state.next_request_id();
    let events = state
        .client
        .request(&IpcMessage::session_create(name, request_id))
        .await
        .map_err(|error| error.to_string())?;

    parse_event_body(&events, EVENT_SESSION_CREATED)
}

#[tauri::command(rename_all = "snake_case")]
pub async fn open_session(
    state: State<'_, AppState>,
    chat_id: i64,
) -> Result<SessionInfo, String> {
    let request_id = state.next_request_id();
    let events = state
        .client
        .request(&IpcMessage::session_open(chat_id, request_id))
        .await
        .map_err(|error| error.to_string())?;

    parse_event_body(&events, EVENT_SESSION_OPENED)
}

#[tauri::command(rename_all = "snake_case")]
pub async fn delete_session(state: State<'_, AppState>, chat_id: i64) -> Result<(), String> {
    let request_id = state.next_request_id();
    state
        .client
        .request(&IpcMessage::session_delete(chat_id, request_id))
        .await
        .map_err(|error| error.to_string())?;
    Ok(())
}

#[tauri::command(rename_all = "snake_case")]
pub async fn rename_session(
    state: State<'_, AppState>,
    chat_id: i64,
    name: String,
) -> Result<SessionInfo, String> {
    let request_id = state.next_request_id();
    let events = state
        .client
        .request(&IpcMessage::session_rename(chat_id, name, request_id))
        .await
        .map_err(|error| error.to_string())?;

    parse_event_body(&events, EVENT_SESSION_RENAMED)
}

#[tauri::command(rename_all = "snake_case")]
pub async fn load_history(
    state: State<'_, AppState>,
    chat_id: i64,
) -> Result<Vec<HistoryMessage>, String> {
    let request_id = state.next_request_id();
    let events = state
        .client
        .request(&IpcMessage::history(chat_id, state.user_id, request_id))
        .await
        .map_err(|error| error.to_string())?;

    parse_event_body(&events, EVENT_HISTORY)
}

#[tauri::command(rename_all = "snake_case")]
pub async fn get_project_state(
    state: State<'_, AppState>,
    chat_id: i64,
) -> Result<ProjectStatePayload, String> {
    let request_id = state.next_request_id();
    let events = state
        .client
        .request(&IpcMessage::project_state(
            chat_id,
            state.user_id,
            request_id,
        ))
        .await
        .map_err(|error| error.to_string())?;

    parse_event_body(&events, EVENT_PROJECT_STATE)
}

#[tauri::command(rename_all = "snake_case")]
pub async fn get_models(state: State<'_, AppState>) -> Result<Vec<TuiModelEntry>, String> {
    let request_id = state.next_request_id();
    let events = state
        .client
        .request(&IpcMessage::models(state.user_id, request_id))
        .await
        .map_err(|error| error.to_string())?;

    parse_event_body(&events, EVENT_MODELS)
}

/// Structured result of a slash command.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct CommandResult {
    pub kind: String,
    pub text: String,
    #[serde(default)]
    pub data: Option<serde_json::Value>,
}

/// Runs a slash command (`/status`, `/usage`, `/cron`, `/stop`, …) and
/// returns the structured result when the daemon supports it.
#[tauri::command(rename_all = "snake_case")]
pub async fn run_command(
    state: State<'_, AppState>,
    chat_id: i64,
    text: String,
) -> Result<CommandResult, String> {
    let request_id = state.next_request_id();
    let events = state
        .client
        .request(&IpcMessage::command(
            chat_id,
            state.user_id,
            text,
            request_id,
        ))
        .await
        .map_err(|error| error.to_string())?;

    let mut output = String::new();
    let mut structured: Option<CommandResult> = None;
    for event in events {
        match event.msg_type.as_str() {
            EVENT_MESSAGE => {
                if !output.is_empty() {
                    output.push('\n');
                }
                output.push_str(&event.body);
            }
            EVENT_COMMAND_RESULT => {
                structured = serde_json::from_str(&event.body).ok();
            }
            _ => {}
        }
    }
    Ok(structured.unwrap_or(CommandResult {
        kind: "text".to_owned(),
        text: output,
        data: None,
    }))
}

#[tauri::command(rename_all = "snake_case")]
pub async fn send_message(
    app: AppHandle,
    state: State<'_, AppState>,
    chat_id: i64,
    text: String,
    mut images: Vec<IpcImage>,
    mut attachments: Vec<IpcAttachment>,
) -> Result<(), String> {
    let client = state.client.clone();
    if client.uses_nas_socket() {
        for image in &mut images {
            if image.upload_id.is_none() {
                if let Some(path) = image.path.clone() {
                    let name = Path::new(&path)
                        .file_name()
                        .and_then(|value| value.to_str())
                        .unwrap_or("image")
                        .to_owned();
                    let upload_id = client
                        .upload_file(&name, "image", &image.media_type, Path::new(&path))
                        .await
                        .map_err(|error| error.to_string())?;
                    image.upload_id = Some(upload_id);
                    image.path = None;
                }
            }
        }
        for attachment in &mut attachments {
            if attachment.upload_id.is_none() && !attachment.path.is_empty() {
                let path = attachment.path.clone();
                let name = attachment.name.clone().unwrap_or_else(|| {
                    Path::new(&path)
                        .file_name()
                        .and_then(|value| value.to_str())
                        .unwrap_or("document")
                        .to_owned()
                });
                let upload_id = client
                    .upload_file(&name, "document", "application/octet-stream", Path::new(&path))
                    .await
                    .map_err(|error| error.to_string())?;
                attachment.upload_id = Some(upload_id);
                attachment.path.clear();
            }
        }
    }

    let (run_id, token) = {
        let mut runs = state.runs.lock().await;
        if runs.contains_key(&chat_id) {
            return Err(format!(
                "Já existe uma resposta em andamento na sessão {}.",
                chat_id
            ));
        }

        let run_id = state.next_run_id();
        let token = CancellationToken::new();
        runs.insert(
            chat_id,
            RunState {
                id: run_id,
                token: token.clone(),
            },
        );
        (run_id, token)
    };

    let client = state.client.clone();
    let user_id = state.user_id;
    let request_id = state.next_request_id();

    tauri::async_runtime::spawn(async move {
        let result = stream_turn(
            &app,
            &client,
            user_id,
            chat_id,
            &text,
            images,
            attachments,
            &request_id,
            token,
        )
        .await;

        if let Err(error) = result {
            let _ = app.emit(
                STREAM_EVENT,
                StreamPayload::Error {
                    chat_id,
                    message: error,
                },
            );
        }

        let state = app.state::<AppState>();
        let mut runs = state.runs.lock().await;
        if runs
            .get(&chat_id)
            .is_some_and(|current| current.id == run_id)
        {
            runs.remove(&chat_id);
        }
    });

    Ok(())
}

#[tauri::command(rename_all = "snake_case")]
pub async fn cancel_run(state: State<'_, AppState>, chat_id: i64) -> Result<bool, String> {
    let found = {
        let mut runs = state.runs.lock().await;
        runs.remove(&chat_id).map(|run| run.token)
    };
    let Some(token) = found else {
        return Ok(false);
    };
    token.cancel();

    let request_id = state.next_request_id();
    let message = IpcMessage::run_cancel(chat_id, state.user_id, None, request_id);
    if let Err(error) = state.client.request(&message).await {
        eprintln!("desktop: run_cancel failed for chat {chat_id}: {error}");
    }
    Ok(true)
}

#[tauri::command(rename_all = "snake_case")]
pub async fn list_runs(
    state: State<'_, AppState>,
    chat_id: i64,
) -> Result<Vec<RunInfo>, String> {
    let request_id = state.next_request_id();
    let events = state
        .client
        .request(&IpcMessage::run_list(chat_id, state.user_id, request_id))
        .await
        .map_err(|error| error.to_string())?;

    parse_event_body(&events, EVENT_RUN_LIST)
}

#[tauri::command(rename_all = "snake_case")]
pub async fn attach_run(
    app: AppHandle,
    state: State<'_, AppState>,
    chat_id: i64,
    run_id: String,
    after_seq: u64,
) -> Result<(), String> {
    let (local_run_id, token) = {
        let mut runs = state.runs.lock().await;
        if runs.contains_key(&chat_id) {
            return Ok(());
        }
        let local_run_id = state.next_run_id();
        let token = CancellationToken::new();
        runs.insert(
            chat_id,
            RunState {
                id: local_run_id,
                token: token.clone(),
            },
        );
        (local_run_id, token)
    };

    let client = state.client.clone();
    let user_id = state.user_id;
    let request_id = state.next_request_id();
    let message = IpcMessage::run_attach(chat_id, user_id, run_id, after_seq, request_id);
    tauri::async_runtime::spawn(async move {
        let result = stream_events(&app, &client, chat_id, message, token).await;
        if let Err(error) = result {
            let _ = app.emit(
                STREAM_EVENT,
                StreamPayload::Error {
                    chat_id,
                    message: error,
                },
            );
        }
        let state = app.state::<AppState>();
        let mut runs = state.runs.lock().await;
        if runs
            .get(&chat_id)
            .is_some_and(|current| current.id == local_run_id)
        {
            runs.remove(&chat_id);
        }
    });
    Ok(())
}

#[tauri::command(rename_all = "snake_case")]
pub fn notify_run(app: AppHandle, title: String, body: String) -> Result<(), String> {
    use tauri_plugin_notification::NotificationExt;
    let _ = app.notification().request_permission();
    app.notification()
        .builder()
        .title(title)
        .body(body)
        .show()
        .map_err(|error| error.to_string())
}

const MAX_DOWNLOAD_BYTES: u64 = 100 * 1024 * 1024;

#[tauri::command(rename_all = "snake_case")]
pub async fn list_files(
    state: State<'_, AppState>,
    chat_id: i64,
) -> Result<Vec<GeneratedFile>, String> {
    let request_id = state.next_request_id();
    let events = state
        .client
        .request(&IpcMessage::file_list(chat_id, state.user_id, request_id))
        .await
        .map_err(|error| error.to_string())?;
    parse_event_body(&events, EVENT_FILE_LIST)
}

#[tauri::command(rename_all = "snake_case")]
pub async fn download_file(
    state: State<'_, AppState>,
    chat_id: i64,
    path: String,
    destination: String,
) -> Result<u64, String> {
    if destination.trim().is_empty() {
        return Err("destino vazio".to_owned());
    }
    let request_id = state.next_request_id();
    let message = IpcMessage::file_download(chat_id, state.user_id, path, request_id);
    let mut stream = state
        .client
        .send(&message)
        .await
        .map_err(|error| error.to_string())?;

    let mut file: Option<tokio::fs::File> = None;
    let mut expected: Option<u64> = None;
    let mut written: u64 = 0;

    loop {
        let event = match stream.next().await.map_err(|error| error.to_string())? {
            Some(event) => event,
            None => {
                let _ = tokio::fs::remove_file(&destination).await;
                return Err("a conexão com o daemon foi encerrada durante o download".to_owned());
            }
        };
        match event.msg_type.as_str() {
            EVENT_FILE_START => {
                let start: FileStartPayload = serde_json::from_str(&event.body)
                    .map_err(|error| format!("file_start inválido: {error}"))?;
                if start.size <= 0 || start.size as u64 > MAX_DOWNLOAD_BYTES {
                    return Err(format!("ficheiro demasiado grande: {} bytes", start.size));
                }
                expected = Some(start.size as u64);
                file = Some(
                    tokio::fs::File::create(&destination)
                        .await
                        .map_err(|error| format!("não foi possível criar o destino: {error}"))?,
                );
            }
            EVENT_FILE_CHUNK => {
                let chunk: FileChunkPayload = serde_json::from_str(&event.body)
                    .map_err(|error| format!("file_chunk inválido: {error}"))?;
                let data = base64::engine::general_purpose::STANDARD
                    .decode(chunk.data.as_bytes())
                    .map_err(|error| format!("chunk base64 inválido: {error}"))?;
                written += data.len() as u64;
                if written > MAX_DOWNLOAD_BYTES {
                    let _ = tokio::fs::remove_file(&destination).await;
                    return Err("download excedeu o limite de 100 MB".to_owned());
                }
                let Some(file) = file.as_mut() else {
                    let _ = tokio::fs::remove_file(&destination).await;
                    return Err("chunk recebido antes de file_start".to_owned());
                };
                file.write_all(&data)
                    .await
                    .map_err(|error| format!("falha ao gravar o ficheiro: {error}"))?;
            }
            EVENT_FILE_END => {
                let _: FileEndPayload = serde_json::from_str(&event.body)
                    .map_err(|error| format!("file_end inválido: {error}"))?;
                if let Some(mut file) = file.take() {
                    file.flush()
                        .await
                        .map_err(|error| format!("falha ao terminar o ficheiro: {error}"))?;
                }
                if let Some(expected) = expected {
                    if written != expected {
                        let _ = tokio::fs::remove_file(&destination).await;
                        return Err(format!(
                            "download incompleto: {written} de {expected} bytes"
                        ));
                    }
                }
                return Ok(written);
            }
            EVENT_ERROR => {
                let _ = tokio::fs::remove_file(&destination).await;
                return Err(if event.error.is_empty() {
                    "o daemon recusou o download".to_owned()
                } else {
                    event.error
                });
            }
            _ => {}
        }
    }
}

#[allow(clippy::too_many_arguments)]
async fn stream_turn(
    app: &AppHandle,
    client: &IpcClient,
    user_id: i64,
    chat_id: i64,
    text: &str,
    images: Vec<IpcImage>,
    attachments: Vec<IpcAttachment>,
    request_id: &str,
    token: CancellationToken,
) -> Result<(), String> {
    let message = IpcMessage::send(chat_id, user_id, text, images, attachments, request_id);
    stream_events(app, client, chat_id, message, token).await
}

async fn stream_events(
    app: &AppHandle,
    client: &IpcClient,
    chat_id: i64,
    message: IpcMessage,
    token: CancellationToken,
) -> Result<(), String> {
    let mut stream = client.send(&message).await.map_err(|error| error.to_string())?;

    // Streaming chunks are coalesced before crossing into the webview. The
    // daemon emits them far faster than a human can read, and one Tauri
    // event per chunk floods the frontend: every chunk triggered a re-render
    // of the transcript and a markdown re-parse of the growing message,
    // which made the window unresponsive during a response.
    const CHUNK_FLUSH_MS: u64 = 40;
    let mut pending_chunk = String::new();
    let mut chunk_timer: Option<std::pin::Pin<Box<tokio::time::Sleep>>> = None;

    loop {
        tokio::select! {
            _ = token.cancelled() => {
                let _ = app.emit(STREAM_EVENT, StreamPayload::Cancelled { chat_id });
                return Ok(());
            }
            // Flush the coalesced chunk on the interval.
            _ = async {
                match chunk_timer.as_mut() {
                    Some(timer) => timer.await,
                    // No pending timer: park forever until a chunk arms one.
                    None => std::future::pending().await,
                }
            } => {
                chunk_timer = None;
                if !pending_chunk.is_empty() {
                    let text = std::mem::take(&mut pending_chunk);
                    let _ = app.emit(
                        STREAM_EVENT,
                        StreamPayload::Chunk { chat_id, text },
                    );
                }
            }
            next = stream.next() => {
                let event = match next.map_err(|error| error.to_string())? {
                    Some(event) => event,
                    None => {
                        let _ = app.emit(
                            STREAM_EVENT,
                            StreamPayload::Error {
                                chat_id,
                                message: "A conexão com o daemon foi encerrada.".to_owned(),
                            },
                        );
                        return Ok(());
                    }
                };

                match event.msg_type.as_str() {
                    EVENT_ACK => {}
                    EVENT_STREAM_CHUNK => {
                        pending_chunk.push_str(&event.body);
                        if chunk_timer.is_none() {
                            chunk_timer = Some(Box::pin(tokio::time::sleep(
                                tokio::time::Duration::from_millis(CHUNK_FLUSH_MS),
                            )));
                        }
                    }
                    EVENT_MESSAGE => {
                        // The final message replaces the streamed text: drop
                        // the pending chunk so it is not appended on top.
                        pending_chunk.clear();
                        chunk_timer = None;
                        let _ = app.emit(
                            STREAM_EVENT,
                            StreamPayload::Message {
                                chat_id,
                                text: event.body,
                            },
                        );
                    }
                    EVENT_PROGRESS => {
                        if let Ok(progress) = serde_json::from_str::<ProgressPayload>(&event.body) {
                            let _ = app.emit(
                                STREAM_EVENT,
                                StreamPayload::Progress { chat_id, progress },
                            );
                        }
                    }
                    EVENT_FILE => {
                        if let Ok(file) = serde_json::from_str::<GeneratedFile>(&event.body) {
                            let _ = app.emit(STREAM_EVENT, StreamPayload::File { chat_id, file });
                        }
                    }
                    EVENT_RUN_STATE => {
                        if let Ok(state) = serde_json::from_str::<RunStatePayload>(&event.body) {
                            if state.state == "cancelled" {
                                if !pending_chunk.is_empty() {
                                    let text = std::mem::take(&mut pending_chunk);
                                    let _ = app.emit(STREAM_EVENT, StreamPayload::Chunk { chat_id, text });
                                }
                                let _ = app.emit(STREAM_EVENT, StreamPayload::Cancelled { chat_id });
                                return Ok(());
                            }
                            if state.state == "failed" {
                                if !pending_chunk.is_empty() {
                                    let text = std::mem::take(&mut pending_chunk);
                                    let _ = app.emit(STREAM_EVENT, StreamPayload::Chunk { chat_id, text });
                                }
                                let message = if state.error.is_empty() {
                                    "Erro desconhecido do daemon.".to_owned()
                                } else {
                                    state.error
                                };
                                let _ = app.emit(STREAM_EVENT, StreamPayload::Error { chat_id, message });
                                return Ok(());
                            }
                        }
                    }
                    EVENT_STREAM_END => {
                        // Flush whatever is still pending before signalling the
                        // end of the turn, so no text is lost.
                        if !pending_chunk.is_empty() {
                            let text = std::mem::take(&mut pending_chunk);
                            let _ = app.emit(
                                STREAM_EVENT,
                                StreamPayload::Chunk { chat_id, text },
                            );
                        }
                        let _ = app.emit(STREAM_EVENT, StreamPayload::Done { chat_id });
                        return Ok(());
                    }
                    EVENT_ERROR => {
                        if !pending_chunk.is_empty() {
                            let text = std::mem::take(&mut pending_chunk);
                            let _ = app.emit(
                                STREAM_EVENT,
                                StreamPayload::Chunk { chat_id, text },
                            );
                        }
                        let message = if event.error.is_empty() {
                            "Erro desconhecido do daemon.".to_owned()
                        } else {
                            event.error
                        };
                        let _ = app.emit(
                            STREAM_EVENT,
                            StreamPayload::Error { chat_id, message },
                        );
                        return Ok(());
                    }
                    _ => {}
                }
            }
        }
    }
}
