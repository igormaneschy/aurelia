use super::*;

const DM: i64 = -9_000_001;

fn live_dm_state() -> (State, tokio::sync::mpsc::UnboundedReceiver<Job>) {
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

fn continuity(state: &str, project: &str, origin: &str) -> ProjectStateContinuity {
    ProjectStateContinuity {
        state: state.into(),
        project: project.into(),
        origin: origin.into(),
        pending_handoffs: 0,
    }
}

fn assert_daemon_caches_cleared(s: &State) {
    assert!(s.project.is_none());
    assert!(s.continuity_by_chat.is_empty());
    assert!(s.files_by_chat.is_empty());
    assert!(s.cron_jobs.is_empty());
    assert!(s.models.is_empty());
    assert!(s.messages.is_empty());
    assert!(s.by_chat.is_empty());
    assert!(s.live_runs.is_empty());
    assert!(s.progress_by_chat.is_empty());
    assert!(s.failed_by_chat.is_empty());
    assert!(s.last_failed_by_chat.is_empty());
    assert!(s.gaps_by_chat.is_empty());
    assert!(s.loading_chat.is_none());
}

#[test]
fn state_reconnect_invalidates_cached_daemon_data() {
    let (mut s, mut jobs) = live_dm_state();
    s.draft = TextEdit::new("rascunho preservado");
    let queued = s.enqueue(DM, "mensagem na fila".into(), Vec::new());
    s.apply_conn(1, true, false, Some(5), None);
    s.project = Some(Project { cwd: "/old".into(), model: "old".into() });
    s.continuity_by_chat.insert(DM, continuity("confirmed", "personal/aurelia", "pi"));
    s.files_by_chat.insert(DM, vec![FileRow { name: "old.txt".into(), path: "old.txt".into(), size: 1, mod_time: None }]);
    s.cron_jobs.push(CronRow { id: "j1".into(), title: "old".into(), schedule: "* * * * *".into(), active: true, next: String::new(), approved: true });
    s.models.push(ModelEntry { provider: "old".into(), id: "old".into() });
    s.messages.push(Msg { user: false, text: "old history".into(), review: None });
    s.by_chat.insert(DM, vec![Msg { user: false, text: "parked".into(), review: None }]);
    s.live_runs.insert(DM, LiveRun { chat_id: DM, msg: 0, user_msg: None, run_id: "run-old".into(), item_id: None, last_seq: 1 });
    s.progress_by_chat.insert(DM, "old progress".into());
    s.failed_by_chat.insert(DM, 0);
    s.last_failed_by_chat.insert(DM, "old retry".into());
    s.gaps_by_chat.insert(DM, 2);
    s.loading_chat = Some(DM);

    s.reconnect();
    assert_daemon_caches_cleared(&s);
    assert_eq!(s.draft.text, "rascunho preservado");
    assert_eq!(s.queues.get(&DM).map(|q| q.items.len()), Some(1));
    assert_eq!(s.queues.get(&DM).and_then(|q| q.items.first()).map(|i| i.id), Some(queued));
    assert_eq!(s.connection_epoch, 1);
    assert!(s.reconnect_pending);
    assert!(matches!(jobs.try_recv(), Ok(Job::Boot)));

    s.apply_bridge(UiEvent::ProjectLoaded { epoch: 1, chat_id: DM, cwd: "/stale".into(), model: "stale".into(), continuity: None });
    assert!(s.project.is_none());

    s.apply_bridge(UiEvent::Conn { epoch: 2, online: true, socket: "s".into(), nas: false, latency_ms: Some(2), error: None });
    assert_eq!(s.connection_epoch, 2);
    assert!(!s.reconnect_pending);
    s.apply_bridge(UiEvent::ProjectLoaded { epoch: 2, chat_id: DM, cwd: "/fresh".into(), model: "fresh".into(), continuity: None });
    assert_eq!(s.project.as_ref().map(|p| p.cwd.as_str()), Some("/fresh"));
}

#[test]
fn stale_terminal_events_cannot_clear_new_item_or_restore_retry() {
    let (mut s, _jobs) = live_dm_state();
    s.apply_conn(2, true, false, Some(1), None);
    s.draft = TextEdit::new("pedido novo");
    send_draft(&mut s);
    let new_item = s.active_items.get(&DM).expect("active item").id;
    let queued = s.enqueue(DM, "depois".into(), Vec::new());
    s.apply_bridge(UiEvent::StreamStarted { epoch: 2, chat_id: DM, item_id: Some(new_item), run_id: "run-new".into(), text: "pedido novo".into() });
    let transcript_len = s.messages.len();
    assert!(s.live_runs.contains_key(&DM));

    s.apply_bridge(UiEvent::StreamFailed { epoch: 1, chat_id: DM, item_id: None, run_id: String::new(), message: "old".into(), retry: "antigo".into() });
    s.apply_bridge(UiEvent::StreamFailed { epoch: 2, chat_id: DM, item_id: None, run_id: "run-old".into(), message: "old".into(), retry: "antigo".into() });
    s.apply_bridge(UiEvent::StreamCancelled { epoch: 2, chat_id: DM, item_id: None, run_id: "run-old".into() });
    s.apply_bridge(UiEvent::StreamDone { epoch: 2, chat_id: DM, item_id: Some(new_item + 99), run_id: "run-old".into(), seq: 1 });
    s.apply_bridge(UiEvent::CancelUnconfirmed { chat_id: DM, run_id: "run-old".into(), message: "cancelamento antigo".into() });
    assert_eq!(s.active_items.get(&DM).map(|item| item.id), Some(new_item));
    assert!(s.live_runs.contains_key(&DM));
    assert_eq!(s.messages.len(), transcript_len);
    assert!(s.last_failed_by_chat.is_empty());
    assert!(s.failed_by_chat.is_empty());
    assert_eq!(s.queues.get(&DM).and_then(|q| q.items.first()).map(|item| item.id), Some(queued));

    let (mut s2, _jobs2) = live_dm_state();
    s2.apply_conn(2, true, false, Some(1), None);
    s2.draft = TextEdit::new("sem stream ainda");
    send_draft(&mut s2);
    let item2 = s2.active_items.get(&DM).expect("active item").id;
    s2.apply_bridge(UiEvent::StreamFailed { epoch: 2, chat_id: DM, item_id: None, run_id: String::new(), message: "sem corr".into(), retry: "retry-sem-corr".into() });
    assert_eq!(s2.active_items.get(&DM).map(|item| item.id), Some(item2));
    assert!(s2.last_failed_by_chat.is_empty());
}

#[test]
fn reconnect_releases_vanished_active_item_and_pauses_queue() {
    let (mut s, _jobs) = live_dm_state();
    s.apply_conn(1, true, false, Some(1), None);
    s.draft = TextEdit::new("em voo");
    send_draft(&mut s);
    assert!(s.active_items.contains_key(&DM));
    let queued = s.enqueue(DM, "próxima".into(), Vec::new());
    s.queues.get_mut(&DM).expect("queue").active = Some(s.active_items.get(&DM).unwrap().id);

    s.reconnect();
    assert!(s.active_items.is_empty());
    let queue = s.queues.get(&DM).expect("queue preserved");
    assert_eq!(queue.items.len(), 1);
    assert_eq!(queue.items[0].id, queued);
    assert!(queue.active.is_none());
    assert!(queue.paused);

    s.apply_bridge(UiEvent::Conn { epoch: 2, online: true, socket: "s".into(), nas: false, latency_ms: Some(1), error: None });
    s.resume_selected_queue();
    assert!(s.active_items.contains_key(&DM));
    assert!(!s.queues.get(&DM).expect("queue").paused);
}

#[test]
fn delayed_history_does_not_clear_newer_failure_state() {
    let (mut s, _jobs) = live_dm_state();
    s.apply_conn(1, true, false, Some(1), None);
    s.draft = TextEdit::new("vai falhar");
    send_draft(&mut s);
    let item = s.active_items.get(&DM).expect("active").id;
    s.apply_bridge(UiEvent::StreamStarted { epoch: 1, chat_id: DM, item_id: Some(item), run_id: "run-fail".into(), text: "vai falhar".into() });
    s.apply_bridge(UiEvent::StreamFailed { epoch: 1, chat_id: DM, item_id: Some(item), run_id: "run-fail".into(), message: "erro".into(), retry: "vai falhar".into() });
    let failed = s.failed_by_chat.get(&DM).copied();
    let retry = s.last_failed_by_chat.get(&DM).cloned();
    let transcript_len = s.messages.len();
    assert!(failed.is_some());
    assert_eq!(retry.as_deref(), Some("vai falhar"));

    s.apply_bridge(UiEvent::HistoryLoaded {
        epoch: 1, chat_id: DM,
        rows: vec![bridge::HistoryRow { user: true, text: "histórico antigo".into(), timestamp: None }],
    });
    assert_eq!(s.failed_by_chat.get(&DM).copied(), failed);
    assert_eq!(s.last_failed_by_chat.get(&DM), retry.as_ref());
    assert_eq!(s.messages.len(), transcript_len);
    assert_eq!(s.failed_by_chat.get(&DM).copied(), failed);
}

#[test]
fn stale_resumed_and_failed_events_cannot_hijack_new_active_item() {
    let (mut s, _jobs) = live_dm_state();
    s.apply_conn(2, true, false, Some(1), None);
    s.draft = TextEdit::new("novo");
    send_draft(&mut s);
    let item = s.active_items.get(&DM).expect("active").id;
    s.loading_chat = Some(DM);

    s.apply_bridge(UiEvent::StreamResumed { epoch: 2, chat_id: DM, item_id: None, run_id: "run-old".into(), seq: 1 });
    assert!(!s.live_runs.contains_key(&DM));
    assert_eq!(s.active_items.get(&DM).map(|a| a.run_id.as_str()), Some(""));

    s.apply_bridge(UiEvent::StreamFailed { epoch: 2, chat_id: DM, item_id: None, run_id: "run-old".into(), message: "old".into(), retry: "antigo".into() });
    assert_eq!(s.loading_chat, Some(DM));
    assert_eq!(s.active_items.get(&DM).map(|a| a.id), Some(item));
    assert!(s.last_failed_by_chat.is_empty());

    s.apply_bridge(UiEvent::StreamResumed { epoch: 2, chat_id: DM, item_id: Some(item), run_id: "run-new".into(), seq: 1 });
    assert!(s.live_runs.contains_key(&DM));
    assert_eq!(s.active_items.get(&DM).map(|a| a.run_id.as_str()), Some("run-new"));
    s.apply_bridge(UiEvent::StreamDone { epoch: 2, chat_id: DM, item_id: None, run_id: "run-old".into(), seq: 2 });
    assert!(s.active_items.contains_key(&DM));
    assert!(s.live_runs.contains_key(&DM));
}

#[test]
fn stale_offline_does_not_overwrite_newer_online() {
    let (mut s, _jobs) = live_dm_state();
    s.apply_conn(2, true, false, Some(1), None);
    let notice_before = s.notice.clone();

    s.apply_bridge(UiEvent::Conn {
        epoch: 1,
        online: false,
        socket: "s".into(),
        nas: false,
        latency_ms: None,
        error: Some("conexão antiga".into()),
    });

    assert!(matches!(s.conn, Conn::Online { .. }));
    assert_eq!(s.notice, notice_before);
    assert_eq!(s.connection_epoch, 2);

    s.apply_conn(1, false, false, None, Some("conexão antiga".into()));
    assert!(matches!(s.conn, Conn::Online { .. }));
    assert_eq!(s.notice, notice_before);
    assert_eq!(s.connection_epoch, 2);
}

#[test]
fn stale_offline_during_pending_reconnect_keeps_connecting() {
    let (mut s, mut jobs) = live_dm_state();
    s.apply_conn(1, true, false, Some(1), None);
    s.reconnect();
    while jobs.try_recv().is_ok() {}

    s.apply_bridge(UiEvent::Conn {
        epoch: 1,
        online: false,
        socket: "s".into(),
        nas: false,
        latency_ms: None,
        error: Some("conexão antiga".into()),
    });

    assert!(matches!(s.conn, Conn::Connecting));
    assert!(s.notice.is_none());
    assert!(s.reconnect_pending);
    assert_eq!(s.connection_epoch, 1);
}

#[test]
fn same_epoch_offline_without_pending_marks_offline() {
    let (mut s, _jobs) = live_dm_state();
    s.apply_conn(1, true, false, Some(1), None);

    s.apply_bridge(UiEvent::Conn {
        epoch: 1,
        online: false,
        socket: "s".into(),
        nas: false,
        latency_ms: None,
        error: Some("queda de rede".into()),
    });

    match &s.conn {
        Conn::Offline { error } => assert_eq!(error, "queda de rede"),
        _ => panic!("expected offline connection"),
    }
    assert_eq!(s.notice.as_deref(), Some("NAS · offline — queda de rede"));
}

#[test]
fn send_during_reconnect_survives_new_epoch_connection() {
    let (mut s, mut jobs) = live_dm_state();
    s.apply_conn(1, true, false, Some(1), None);
    s.reconnect();
    while jobs.try_recv().is_ok() {}
    s.draft = TextEdit::new("durante reconnect");
    send_draft(&mut s);
    let item = s.active_items.get(&DM).expect("active send").id;

    s.apply_bridge(UiEvent::Conn { epoch: 2, online: true, socket: "s".into(), nas: false, latency_ms: Some(1), error: None });
    assert_eq!(s.connection_epoch, 2);
    assert!(!s.reconnect_pending);
    assert_eq!(s.active_items.get(&DM).map(|a| a.id), Some(item));
    s.apply_bridge(UiEvent::StreamStarted { epoch: 2, chat_id: DM, item_id: Some(item), run_id: "run-2".into(), text: "durante reconnect".into() });
    assert!(s.live_runs.contains_key(&DM));
    assert_eq!(s.messages.len(), 2);
}
