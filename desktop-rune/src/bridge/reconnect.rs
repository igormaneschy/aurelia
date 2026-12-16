use super::*;

pub(super) fn record_last_seq(inner: &mut RegistryInner, run_id: &str, seq: u64) {
    if run_id.is_empty() || seq == 0 {
        return;
    }
    let entry = inner.last_seq_by_run.entry(run_id.to_owned()).or_insert(seq);
    if seq > *entry {
        *entry = seq;
    }
}

impl RunRegistry {
    pub(super) fn claim_terminal_for_cancel(
        &self,
        chat_id: i64,
        epoch: u64,
        generation: Option<u64>,
        run_id: &str,
        item_id: Option<u64>,
    ) -> Option<ActiveStreamSnapshot> {
        let Some(generation) = generation else { return None };
        let mut inner = self.inner.lock().unwrap();
        if inner.connection_epoch != epoch {
            return None;
        }
        let matches = inner.active.get(&chat_id).is_some_and(|stream| {
            stream.epoch == epoch
                && stream.generation == generation
                && stream_correlates(stream, run_id, item_id)
        });
        if !matches {
            return None;
        }
        let stream = inner.active.remove(&chat_id)?;
        if !stream.run_id.is_empty() {
            record_last_seq(&mut inner, &stream.run_id, stream.last_seq);
        }
        Some(ActiveStreamSnapshot {
            epoch: stream.epoch,
            generation: stream.generation,
            item_id: stream.item_id,
            run_id: stream.run_id,
            cancel_requested: stream.cancel_requested,
        })
    }

    pub(super) fn is_epoch_current(&self, epoch: u64) -> bool {
        self.inner.lock().unwrap().connection_epoch == epoch
    }

    pub(super) fn advance_connection_epoch(&self) -> u64 {
        let epoch = {
            let mut inner = self.inner.lock().unwrap();
            inner.connection_epoch += 1;
            let epoch = inner.connection_epoch;
            let stale = std::mem::take(&mut inner.active);
            for (_, stream) in stale {
                if !stream.run_id.is_empty() {
                    record_last_seq(&mut inner, &stream.run_id, stream.last_seq);
                }
            }
            epoch
        };
        self.notify.notify_waiters();
        epoch
    }

    pub(super) fn current_epoch(&self) -> u64 {
        self.inner.lock().unwrap().connection_epoch
    }
}

impl<P> Worker<P>
where
    P: Fn(UiEvent) + Sync + Send + Clone + 'static,
{
    pub(super) async fn session_run_list(&mut self, chat_id: i64) -> Vec<RunInfo> {
        let request_id = next_request_id();
        let message = IpcMessage::run_list(chat_id, user_id(), request_id);
        match tokio::time::timeout(self.timeouts.request, self.client.request(&message)).await {
            Ok(Ok(events)) => parse_event::<Vec<RunInfo>>(&events, EVENT_RUN_LIST).unwrap_or_default(),
            _ => Vec::new(),
        }
    }

    pub(super) async fn session_runs(
        &mut self,
        sessions: &[SessionInfo],
    ) -> (HashSet<i64>, Vec<(i64, String, u64)>, Vec<(i64, String)>) {
        let mut busy = HashSet::new();
        let mut running = Vec::new();
        let mut latest_terminal = Vec::new();
        for session in sessions {
            let runs = self.session_run_list(session.chat_id).await;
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
        (busy, running, latest_terminal)
    }

    pub(super) async fn fetch_boot_sessions(&mut self) -> Option<Vec<SessionInfo>> {
        let request_id = next_request_id();
        let events = match self.request(IpcMessage::sessions(request_id)).await {
            Ok(events) => events,
            Err(error) => {
                self.report("sessions", &error);
                return None;
            }
        };
        match parse_event(&events, EVENT_SESSIONS) {
            Ok(sessions) => Some(sessions),
            Err(message) => {
                self.emit(UiEvent::Failed { message });
                None
            }
        }
    }

    pub(super) async fn ping_boot(&mut self, epoch: u64) -> bool {
        match self.client.ping().await {
            Ok(latency) => {
                let millis = latency.as_millis() as u64;
                eprintln!("[aurelia-rune] ping {} ms", millis);
                self.emit(self.online(epoch, Some(millis)));
                true
            }
            Err(error) => {
                self.report("ping", &error);
                false
            }
        }
    }
}

#[allow(clippy::too_many_arguments)]
pub(super) fn claim_terminal_failed<P>(
    post: &P,
    registry: &RunRegistry,
    epoch: u64,
    chat_id: i64,
    item_id: Option<u64>,
    generation: u64,
    run_id: &str,
    message: String,
    retry: String,
) where
    P: Fn(UiEvent) + Sync,
{
    if !registry.is_epoch_current(epoch) {
        return;
    }
    if let Some(snapshot) = registry.claim_terminal(chat_id, generation) {
        let event_item = snapshot.item_id.or(item_id);
        let event_run = resolve_run_id(&snapshot, run_id);
        post_stream_failed(post, epoch, chat_id, event_item, event_run, message, retry);
    }
}

pub(super) fn post_stream_cancelled<P>(
    post: &P,
    epoch: u64,
    chat_id: i64,
    snapshot: &ActiveStreamSnapshot,
    item_id: Option<u64>,
    run_id: &str,
) where
    P: Fn(UiEvent) + Sync,
{
    post(UiEvent::StreamCancelled {
        epoch,
        chat_id,
        item_id: snapshot.item_id.or(item_id),
        run_id: resolve_run_id(snapshot, run_id),
    });
}

pub(super) fn post_stream_done<P>(
    post: &P,
    epoch: u64,
    chat_id: i64,
    snapshot: &ActiveStreamSnapshot,
    item_id: Option<u64>,
    run_id: &str,
    seq: u64,
) where
    P: Fn(UiEvent) + Sync,
{
    post(UiEvent::StreamDone {
        epoch,
        chat_id,
        item_id: snapshot.item_id.or(item_id),
        run_id: resolve_run_id(snapshot, run_id),
        seq,
    });
}

pub(super) fn post_stream_failed<P>(
    post: &P,
    epoch: u64,
    chat_id: i64,
    item_id: Option<u64>,
    run_id: String,
    message: String,
    retry: String,
) where
    P: Fn(UiEvent) + Sync,
{
    post(UiEvent::StreamFailed { epoch, chat_id, item_id, run_id, message, retry });
}

pub(super) fn resolve_run_id(snapshot: &ActiveStreamSnapshot, fallback: &str) -> String {
    if snapshot.run_id.is_empty() { fallback.to_owned() } else { snapshot.run_id.clone() }
}

pub(super) async fn wait_for_cancel_terminal(registry: &RunRegistry, chat_id: i64, timeout: Duration) -> bool {
    let deadline = Instant::now() + timeout;
    loop {
        if registry.snapshot(chat_id).is_none() {
            return true;
        }
        if Instant::now() >= deadline {
            return false;
        }
        tokio::time::sleep(Duration::from_millis(10)).await;
    }
}

pub(super) async fn cancel_request(client: &IpcClient, timeout: Duration, message: IpcMessage) -> bool {
    match tokio::time::timeout(timeout, client.request(&message)).await {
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
                false
            } else {
                true
            }
        }
        Ok(Err(error)) => {
            eprintln!("[aurelia-rune] run_cancel falhou: {error}");
            false
        }
        Err(_) => {
            eprintln!("[aurelia-rune] run_cancel sem resposta a tempo");
            false
        }
    }
}

pub(super) fn cancel_unconfirmed<P>(post: &P, chat_id: i64, run_id: &str, message: String)
where
    P: Fn(UiEvent) + Sync,
{
    post(UiEvent::CancelUnconfirmed {
        chat_id,
        run_id: run_id.to_owned(),
        message,
    });
}

pub(super) fn stream_correlates(stream: &ActiveStream, run_id: &str, item_id: Option<u64>) -> bool {
    let run_ok = run_id.is_empty() || stream.run_id.is_empty() || stream.run_id == run_id;
    let item_ok = item_id.is_none() || stream.item_id.is_none() || stream.item_id == item_id;
    run_ok && item_ok
}

pub(super) fn session_rows(sessions: &[SessionInfo], busy: &HashSet<i64>) -> Vec<SessionRow> {
    sessions
        .iter()
        .map(|session| SessionRow {
            busy: busy.contains(&session.chat_id),
            chat_id: session.chat_id,
            title: if session.name.is_empty() {
                format!("Sessão {}", session.chat_id)
            } else {
                session.name.clone()
            },
            subtitle: match session.message_count {
                1 => "1 mensagem".to_owned(),
                count => format!("{count} mensagens"),
            },
        })
        .collect()
}

pub(super) fn disconnected_event(
    epoch: u64,
    socket: String,
    nas: bool,
    message: String,
) -> UiEvent {
    UiEvent::Conn {
        epoch,
        online: false,
        socket,
        nas,
        latency_ms: None,
        error: Some(message),
    }
}

pub(super) fn post_cancel_unconfirmed<P>(
    post: &P,
    chat_id: i64,
    run_id: &str,
    state: CancelState,
) where
    P: Fn(UiEvent) + Sync,
{
    let message = match state {
        CancelState::Running => "Cancelamento não confirmado: a execução continua.".to_owned(),
        CancelState::Other(state) => {
            format!("Cancelamento não confirmado: a execução já terminou ({state}).")
        }
        CancelState::Unknown => {
            "Cancelamento não confirmado: não foi possível consultar o estado da execução."
                .to_owned()
        }
        CancelState::Cancelled => return,
    };
    cancel_unconfirmed(post, chat_id, run_id, message);
}

pub(super) fn post_send_failure<P>(
    post: &P,
    registry: &RunRegistry,
    epoch: u64,
    chat_id: i64,
    item_id: Option<u64>,
    generation: u64,
    message: String,
    retry: String,
) where
    P: Fn(UiEvent) + Sync,
{
    if registry.is_epoch_current(epoch)
        && let Some(snapshot) = registry.claim_terminal(chat_id, generation)
    {
        let event_item = snapshot.item_id.or(item_id);
        post_stream_failed(post, epoch, chat_id, event_item, snapshot.run_id, message, retry);
    }
    registry.notify_waiters();
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn reconnect_preserves_higher_last_seen_sequence() {
        let registry = RunRegistry::new();
        let epoch1 = registry.advance_connection_epoch();
        registry.register(epoch1, 1, None, Some("run-a".into()), 5).expect("register");
        let epoch2 = registry.advance_connection_epoch();
        assert!(epoch2 > epoch1);
        assert_eq!(registry.last_seen_seq("run-a"), Some(5));
        let generation = registry.register(epoch2, 1, None, Some("run-a".into()), 2).expect("register2");
        assert!(registry.claim_terminal(1, generation).is_some());
        assert_eq!(registry.last_seen_seq("run-a"), Some(5));
    }
}
