use super::*;

fn reconnect_cases_server(
    old_release_rx: Arc<Mutex<std_mpsc::Receiver<()>>>,
    calls: Arc<std::sync::atomic::AtomicUsize>,
) -> TestServer {
    TestServer::start(move |request, mut stream| {
        match request["type"].as_str().unwrap_or_default() {
            "sessions" => {
                let body = serde_json::json!([{
                    "chat_id": A,
                    "name": "A",
                    "message_count": 1,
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
                let call = calls.fetch_add(1, std::sync::atomic::Ordering::SeqCst);
                if call == 0 {
                    let _ = old_release_rx.lock().unwrap().recv();
                    write_chunk(&mut stream, "run-a", 2, "antigo");
                    write_run_state(&mut stream, A, "run-a", "failed", 3);
                } else {
                    write_chunk(&mut stream, "run-a", 2, "novo");
                    write_run_state(&mut stream, A, "run-a", "completed", 3);
                }
                write_end(&mut stream);
            }
            _ => write_end(&mut stream),
        }
    })
}

fn assert_old_epoch_events_dropped(
    events: &std_mpsc::Receiver<UiEvent>,
    server: &TestServer,
    attach_calls: &Arc<std::sync::atomic::AtomicUsize>,
) {
    let deadline = Instant::now() + Duration::from_millis(250);
    while Instant::now() < deadline {
        let left = deadline.saturating_duration_since(Instant::now());
        if let Ok(event) = events.recv_timeout(left) {
            assert!(!matches!(event, UiEvent::StreamFailed { .. }), "old epoch failure leaked: {event:?}");
            assert!(!matches!(&event, UiEvent::StreamChunk { chat_id, text, .. } if *chat_id == A && text == "antigo"));
        }
    }
    assert_eq!(server.count_requests("run_attach"), 2, "late old stream must not reattach");
    assert_eq!(attach_calls.load(std::sync::atomic::Ordering::SeqCst), 2);
}

#[test]
fn reconnect_boot_reattaches_active_run_once_without_old_epoch_events() {
    let (old_release_tx, old_release_rx) = std_mpsc::channel::<()>();
    let old_release_rx = Arc::new(Mutex::new(old_release_rx));
    let attach_calls = Arc::new(std::sync::atomic::AtomicUsize::new(0));
    let server = reconnect_cases_server(old_release_rx, attach_calls.clone());
    let (jobs, events) = spawn_worker(server.socket(), Timeouts::default());
    jobs.send(Job::Boot).unwrap();
    let first = drain_until(&events, Duration::from_secs(2), |event| {
        matches!(event, UiEvent::StreamResumed { chat_id, epoch, .. } if *chat_id == A && *epoch == 1)
    });
    assert!(first.iter().any(|event| matches!(
        event,
        UiEvent::Conn { epoch: 1, online: true, .. }
    )));
    jobs.send(Job::Boot).unwrap();
    let second = drain_until(&events, Duration::from_secs(2), |event| {
        matches!(event, UiEvent::StreamDone { chat_id, epoch, .. } if *chat_id == A && *epoch == 2)
    });
    assert!(second.iter().any(|event| matches!(
        event,
        UiEvent::Conn { epoch: 2, online: true, .. }
    )));
    let text = stream_chunk_text(&second, A);
    assert!(text.contains("novo"), "new epoch attach progress missing: {text}");
    assert!(!text.contains("antigo"), "old epoch chunk leaked: {text}");
    assert_eq!(attach_calls.load(std::sync::atomic::Ordering::SeqCst), 2);
    assert_eq!(server.count_requests("run_attach"), 2, "one attach per reconnect");
    assert_eq!(server.count_requests("send"), 0, "no new turn is started");
    let _ = old_release_tx.send(());
    assert_old_epoch_events_dropped(&events, &server, &attach_calls);
    drop(jobs);
}
