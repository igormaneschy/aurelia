use super::*;

pub(super) fn demo_state_fixtures() -> (Vec<Session>, HashMap<i64, Vec<FileRow>>) {
    let s = |id: &str, chat_id: i64, title: &str, subtitle: &str, detail: &str, status| Session {
        id: id.into(),
        chat_id,
        title: title.into(),
        subtitle: subtitle.into(),
        detail: detail.into(),
        status,
        unread: 0,
    };
    let sessions = vec![
        s("s1", -9_001_000, "DM principal", "~/aurelia", "agora", Status::Unread),
        s("s2", -9_001_001, "aurelia — hotfix ipc", "aurelia/ipc", "há 2 h", Status::Busy),
        s("s3", -9_001_002, "revisão do backlog", "aurelia", "ontem", Status::Idle),
        s("s4", -9_001_003, "ideias desktop", "~/ideias", "há 3 d", Status::Unread),
    ];
    let files_by_chat = HashMap::from([(
        sessions[0].chat_id,
        vec![
            FileRow { name: "patch-ipc.diff".into(), path: "patch-ipc.diff".into(), size: 1024, mod_time: None },
            FileRow { name: "relatorio-hotfix.md".into(), path: "relatorio-hotfix.md".into(), size: 2048, mod_time: None },
        ],
    )]);
    (sessions, files_by_chat)
}

impl State {
    pub(super) fn invalidate_daemon_state(&mut self) {
        self.project = None;
        self.continuity_by_chat.clear();
        self.files_by_chat.clear();
        self.cron_jobs.clear();
        self.models.clear();
        self.messages.clear();
        self.by_chat.clear();
        self.last_user_message_at.clear();
        self.live_runs.clear();
        self.progress_by_chat.clear();
        self.failed_by_chat.clear();
        self.last_failed_by_chat.clear();
        self.gaps_by_chat.clear();
        self.loading_chat = None;
        self.active_items.clear();
        for queue in self.queues.values_mut() {
            queue.active = None;
            if !queue.items.is_empty() {
                queue.paused = true;
            }
        }
    }

    pub(super) fn should_discard_history(&mut self, chat_id: i64) -> bool {
        if self.live_runs.contains_key(&chat_id) {
            return false;
        }
        let stale = self.failed_by_chat.contains_key(&chat_id)
            || self.last_failed_by_chat.contains_key(&chat_id)
            || self.active_items.contains_key(&chat_id);
        if stale && self.selected_chat() == Some(chat_id) {
            if self.loading_chat == Some(chat_id) {
                self.loading_chat = None;
            }
            self.draft.focused = true;
        }
        stale
    }

    pub(super) fn accepts_epoch(&self, event: &UiEvent) -> bool {
        match event {
            UiEvent::Conn { epoch, online, .. } => {
                *epoch > self.connection_epoch
                    || (!self.reconnect_pending && *epoch == self.connection_epoch)
                    || (!*online && *epoch < self.connection_epoch)
            }
            UiEvent::HistoryLoaded { epoch, .. }
            | UiEvent::StreamStarted { epoch, .. }
            | UiEvent::StreamResumed { epoch, .. }
            | UiEvent::StreamChunk { epoch, .. }
            | UiEvent::StreamMessage { epoch, .. }
            | UiEvent::StreamProgress { epoch, .. }
            | UiEvent::StreamGap { epoch, .. }
            | UiEvent::StreamDone { epoch, .. }
            | UiEvent::StreamCancelled { epoch, .. }
            | UiEvent::StreamFailed { epoch, .. }
            | UiEvent::ProjectLoaded { epoch, .. }
            | UiEvent::FilesLoaded { epoch, .. }
            | UiEvent::CommandDone { epoch, .. } => {
                !self.reconnect_pending && *epoch == self.connection_epoch
            }
            _ => !self.reconnect_pending,
        }
    }

    pub(super) fn apply_conn(
        &mut self,
        epoch: u64,
        online: bool,
        nas: bool,
        latency_ms: Option<u64>,
        error: Option<String>,
    ) {
        if epoch < self.connection_epoch {
            if !online {
                let message = error.unwrap_or_else(|| "erro de conexão".into());
                self.conn = Conn::Offline { error: message.clone() };
                self.notice = Some(format!("NAS · offline — {message}"));
            }
            return;
        }
        if epoch > self.connection_epoch {
            let already_invalidated = self.reconnect_pending;
            self.connection_epoch = epoch;
            if !already_invalidated {
                self.invalidate_daemon_state();
            }
        }
        self.reconnect_pending = false;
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

    pub(super) fn stream_target(
        &self,
        chat_id: i64,
        item_id: Option<u64>,
        run_id: &str,
    ) -> Option<LiveRun> {
        if let Some(id) = item_id
            && !self.active_matches(chat_id, Some(id))
        {
            return None;
        }
        let live = self.live_runs.get(&chat_id)?;
        if live.item_id.is_some() && item_id != live.item_id {
            return None;
        }
        if !live.run_id.is_empty() && run_id != live.run_id {
            return None;
        }
        if live.item_id.is_none()
            && item_id.is_none()
            && run_id.is_empty()
            && self.active_items.contains_key(&chat_id)
        {
            return None;
        }
        Some(live.clone())
    }

    pub(super) fn correlated_active_item(
        &self,
        chat_id: i64,
        item_id: Option<u64>,
        run_id: &str,
    ) -> Option<u64> {
        let active = self.active_items.get(&chat_id)?;
        match item_id {
            Some(id) if id == active.id => Some(active.id),
            Some(_) => None,
            None if !run_id.is_empty()
                && !active.run_id.is_empty()
                && active.run_id == run_id =>
            {
                Some(active.id)
            }
            None => None,
        }
    }
}
