//! `--probe`: one real round-trip against the daemon, without the UI.
//!
//! Resolves the socket, pings, lists sessions, loads the DM history and sends one
//! message, collecting the stream until `stream_end` (180 s cap). Exit code 0 only
//! when the stream ended cleanly.

use std::time::{Duration, Instant};

use aurelia_ipc::{
    IpcClient, IpcEvent, IpcMessage, SessionInfo, EVENT_ERROR, EVENT_HISTORY, EVENT_MESSAGE,
    EVENT_SESSIONS, EVENT_STREAM_CHUNK, EVENT_STREAM_END,
};

/// Local TUI DM chat id shared with the desktop client.
const DM_CHAT_ID: i64 = -9_000_001;

const DEFAULT_TEXT: &str = "Spike P1 (desktop-rune): responde só com a palavra pong.";
const REQUEST_TIMEOUT: Duration = Duration::from_secs(20);
const STREAM_TIMEOUT: Duration = Duration::from_secs(180);

/// Runs the probe and exits the process with 0 (ok) or 1 (first failure).
pub fn run() -> ! {
    let outcome = tokio::runtime::Builder::new_current_thread()
        .enable_all()
        .build()
        .map_err(|error| format!("runtime tokio: {error}"))
        .and_then(|runtime| runtime.block_on(probe()));

    match outcome {
        Ok(()) => {
            eprintln!("[aurelia-rune] probe ok");
            std::process::exit(0);
        }
        Err(message) => {
            eprintln!("[aurelia-rune] probe falhou: {message}");
            std::process::exit(1);
        }
    }
}

async fn probe() -> Result<(), String> {
    let path = IpcClient::default_path().map_err(|error| error.to_string())?;
    let client = IpcClient::new(&path);
    println!("socket: {}", path.display());

    let latency = client.ping().await.map_err(|error| error.to_string())?;
    println!("ping: {} ms", latency.as_millis());

    let events = request_with_timeout(
        &client,
        &IpcMessage::sessions("probe-sessions"),
        "timeout ao listar sessões",
    )
    .await?;
    let sessions: Vec<SessionInfo> = parse(&events, EVENT_SESSIONS)?;
    println!("sessions: {}", sessions.len());
    for session in &sessions {
        let title = if session.name.is_empty() {
            format!("(sem nome {})", session.chat_id)
        } else {
            session.name.clone()
        };
        println!("  {} · {} · {} msgs", session.chat_id, title, session.message_count);
    }

    let events = request_with_timeout(
        &client,
        &IpcMessage::history(DM_CHAT_ID, 0, "probe-history"),
        "timeout ao carregar o histórico",
    )
    .await?;
    let history: Vec<serde_json::Value> = parse(&events, EVENT_HISTORY)?;
    println!("dm {}: {} mensagens", DM_CHAT_ID, history.len());

    let text = std::env::var("AURELIA_PROBE_TEXT").unwrap_or_else(|_| DEFAULT_TEXT.to_owned());
    let started = Instant::now();
    let mut stream = client
        .send(&IpcMessage::send(
            DM_CHAT_ID,
            0,
            text.clone(),
            vec![],
            vec![],
            "probe-send",
        ))
        .await
        .map_err(|error| error.to_string())?;

    let mut chunks = 0usize;
    let mut answer = String::new();
    let mut full_messages = 0usize;
    let collected = tokio::time::timeout(STREAM_TIMEOUT, async {
        while let Some(event) = stream.next().await.map_err(|error| error.to_string())? {
            match event.msg_type.as_str() {
                EVENT_STREAM_CHUNK => {
                    chunks += 1;
                    answer.push_str(&event.body);
                }
                EVENT_MESSAGE => {
                    // Short replies arrive whole instead of streamed.
                    full_messages += 1;
                    answer = event.body.clone();
                }
                EVENT_STREAM_END => return Ok(true),
                EVENT_ERROR => {
                    return Err(if event.error.is_empty() {
                        "erro do daemon sem mensagem".to_owned()
                    } else {
                        event.error
                    });
                }
                _ => {}
            }
        }
        Ok(false)
    })
    .await;

    let elapsed = started.elapsed();
    let finished = match collected {
        Ok(result) => result?,
        Err(_) => return Err(format!("stream sem fim em {}s", STREAM_TIMEOUT.as_secs())),
    };

    let prefix: String = answer.chars().take(200).collect();
    println!("duração: {:.1}s", elapsed.as_secs_f64());
    println!("chunks: {chunks} · mensagens completas: {full_messages}");
    println!("resposta: {prefix}");

    if finished {
        Ok(())
    } else {
        Err("o daemon fechou sem stream_end".to_owned())
    }
}

/// A request/response exchange capped like the bridge's, with a readable timeout error.
async fn request_with_timeout(
    client: &IpcClient,
    message: &IpcMessage,
    timeout_message: &str,
) -> Result<Vec<IpcEvent>, String> {
    match tokio::time::timeout(REQUEST_TIMEOUT, client.request(message)).await {
        Ok(Ok(events)) => Ok(events),
        Ok(Err(error)) => Err(error.to_string()),
        Err(_) => Err(timeout_message.to_owned()),
    }
}

fn parse<T: serde::de::DeserializeOwned>(
    events: &[IpcEvent],
    kind: &str,
) -> Result<T, String> {
    let event = events
        .iter()
        .find(|event| event.msg_type == kind)
        .ok_or_else(|| format!("o daemon não retornou o evento {kind}"))?;
    serde_json::from_str(&event.body)
        .map_err(|error| format!("resposta {kind} inválida: {error}"))
}