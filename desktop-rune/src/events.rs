//! Stream/error event application and the thin `UiEvent` dispatch for the Rune client.
//! Extracted from `main.rs` (rune-state-decomposition); epoch guard and `Conn` stay in `state_reconnect.rs`.

use super::*;

impl State {
    /// Pure application of one IPC event; returns follow-up jobs for the caller to dispatch.
    pub(crate) fn apply_bridge(&mut self, event: UiEvent) -> Vec<Job> {
        let mut follow = Vec::new();
        if !self.accepts_epoch(&event) {
            return follow;
        }
        match event {
            UiEvent::Conn { epoch, online, nas, latency_ms, error, .. } => {
                self.apply_conn(epoch, online, nas, latency_ms, error);
            }
            UiEvent::SessionsLoaded(rows) => follow.extend(self.apply_sessions(rows)),
            UiEvent::LatestRuns { runs } => self.apply_latest_runs(runs),
            UiEvent::HistoryLoaded { chat_id, rows, .. } => self.apply_history_event(chat_id, rows),
            UiEvent::StreamStarted { .. }
            | UiEvent::StreamResumed { .. }
            | UiEvent::StreamChunk { .. }
            | UiEvent::StreamMessage { .. }
            | UiEvent::StreamProgress { .. }
            | UiEvent::StreamGap { .. }
            | UiEvent::StreamDone { .. }
            | UiEvent::StreamCancelled { .. }
            | UiEvent::StreamFailed { .. }
            | UiEvent::CancelUnconfirmed { .. }
            | UiEvent::Failed { .. } => follow.extend(self.apply_stream_event(event)),
            UiEvent::ProjectLoaded { .. }
            | UiEvent::FileGenerated { .. }
            | UiEvent::FilesLoaded { .. }
            | UiEvent::ModelsLoaded(_)
            | UiEvent::CommandDone { .. }
            | UiEvent::DownloadProgress { .. }
            | UiEvent::DownloadDone { .. }
            | UiEvent::DownloadFailed { .. } => follow.extend(self.apply_resource_event(event)),
            UiEvent::SessionCreated { chat_id, name } => follow.extend(self.apply_session_created(chat_id, name)),
            UiEvent::SessionDeleted { chat_id } => follow.extend(self.apply_session_deleted(chat_id)),
            UiEvent::SessionRenamed { chat_id, name } => self.apply_session_renamed(chat_id, name),
        }
        follow
    }

    /// Fine-grained dispatch of the stream/error events owned by this module.
    fn apply_stream_event(&mut self, event: UiEvent) -> Vec<Job> {
        let mut follow = Vec::new();
        match event {
            UiEvent::StreamStarted { chat_id, item_id, run_id, text, .. } => {
                follow.extend(self.apply_stream_started(chat_id, item_id, run_id, text));
            }
            UiEvent::StreamResumed { chat_id, item_id, run_id, seq, .. } => {
                follow.extend(self.apply_stream_resumed(chat_id, item_id, run_id, seq));
            }
            UiEvent::StreamChunk { chat_id, item_id, run_id, seq, text, .. } => {
                follow.extend(self.apply_stream_chunk(chat_id, item_id, run_id, seq, text));
            }
            UiEvent::StreamMessage { chat_id, item_id, run_id, seq, text, .. } => {
                follow.extend(self.apply_stream_message(chat_id, item_id, run_id, seq, text));
            }
            UiEvent::StreamProgress { chat_id, item_id, run_id, seq, label, .. } => {
                follow.extend(self.apply_stream_progress(chat_id, item_id, run_id, seq, label));
            }
            UiEvent::StreamGap { chat_id, run_id, seq, dropped, .. } => {
                follow.extend(self.apply_stream_gap(chat_id, run_id, seq, dropped));
            }
            UiEvent::StreamDone { chat_id, item_id, run_id, seq, .. } => {
                follow.extend(self.apply_stream_done(chat_id, item_id, run_id, seq));
            }
            UiEvent::StreamCancelled { chat_id, item_id, run_id, .. } => {
                follow.extend(self.apply_stream_cancelled(chat_id, item_id, run_id));
            }
            UiEvent::StreamFailed { chat_id, item_id, run_id, message, retry, .. } => {
                follow.extend(self.apply_stream_failed(chat_id, item_id, run_id, message, retry));
            }
            UiEvent::CancelUnconfirmed { chat_id, message, .. } => {
                follow.extend(self.apply_cancel_unconfirmed(chat_id, message));
            }
            UiEvent::Failed { message } => follow.extend(self.apply_failed(message)),
            // Only the stream/error variants are routed here; anything else is a dispatch bug.
            other => {
                debug_assert!(false, "unexpected event routed to apply_stream_event: {other:?}");
                drop(other);
            }
        }
        follow
    }

    fn apply_stream_started(
        &mut self,
        chat_id: i64,
        item_id: Option<u64>,
        run_id: String,
        text: String,
    ) -> Vec<Job> {
        let follow = Vec::new();
        if let Some(id) = item_id
            && !self.active_matches(chat_id, Some(id))
        {
            return follow;
        }
        if item_id.is_none()
            && self.active_items.contains_key(&chat_id)
            && self.correlated_active_item(chat_id, None, &run_id).is_none()
        {
            return follow;
        }
        if let Some(live) = self.live_runs.get(&chat_id) {
            if !run_id.is_empty() && !live.run_id.is_empty() && live.run_id != run_id {
                return follow;
            }
            return follow;
        }
        let (msg, user_msg) = {
            let transcript = self.transcript_mut(chat_id);
            transcript.push(Msg { user: true, text, review: None });
            transcript.push(Msg { user: false, text: String::new(), review: None });
            (transcript.len() - 1, Some(transcript.len() - 2))
        };
        self.live_runs.insert(
            chat_id,
            LiveRun {
                chat_id,
                msg,
                user_msg,
                run_id: run_id.clone(),
                item_id,
                last_seq: 0,
            },
        );
        self.adopt_run_id(chat_id, item_id, &run_id);
        self.mark_running(chat_id, true);
        self.progress_by_chat
            .insert(chat_id, "Aurelia trabalhando…".to_owned());
        self.failed_by_chat.remove(&chat_id);
        self.last_failed_by_chat.remove(&chat_id);
        self.gaps_by_chat.remove(&chat_id);
        follow
    }

    fn apply_stream_resumed(
        &mut self,
        chat_id: i64,
        item_id: Option<u64>,
        run_id: String,
        seq: u64,
    ) -> Vec<Job> {
        let follow = Vec::new();
        if let Some(live) = self.live_runs.get(&chat_id) {
            if !run_id.is_empty() && !live.run_id.is_empty() && live.run_id != run_id {
                return follow;
            }
            return follow;
        }
        if self.active_items.contains_key(&chat_id)
            && self.correlated_active_item(chat_id, item_id, &run_id).is_none()
        {
            return follow;
        }
        let msg = {
            let transcript = self.transcript_mut(chat_id);
            let msg = transcript.len();
            transcript.push(Msg { user: false, text: String::new(), review: None });
            msg
        };
        self.live_runs.insert(
            chat_id,
            LiveRun {
                chat_id,
                msg,
                user_msg: None,
                run_id: run_id.clone(),
                item_id,
                last_seq: seq,
            },
        );
        self.adopt_run_id(chat_id, item_id, &run_id);
        self.mark_running(chat_id, true);
        self.progress_by_chat
            .insert(chat_id, "Aurelia trabalhando…".to_owned());
        self.failed_by_chat.remove(&chat_id);
        self.last_failed_by_chat.remove(&chat_id);
        follow
    }

    fn apply_stream_chunk(
        &mut self,
        chat_id: i64,
        item_id: Option<u64>,
        run_id: String,
        seq: u64,
        text: String,
    ) -> Vec<Job> {
        let follow = Vec::new();
        let Some(live) = self.stream_target(chat_id, item_id, &run_id) else {
            return follow;
        };
        if seq > 0 && live.last_seq > 0 && seq <= live.last_seq {
            return follow;
        }
        self.record_stream_gap(chat_id, seq, live.last_seq);
        if let Some(run) = self.live_runs.get_mut(&chat_id) {
            if run.run_id.is_empty() && !run_id.is_empty() {
                run.run_id = run_id.clone();
            }
            if run.item_id.is_none() && item_id.is_some() {
                run.item_id = item_id;
            }
            if seq > 0 {
                run.last_seq = seq;
            }
            let msg = run.msg;
            if let Some(message) = self.transcript_mut(chat_id).get_mut(msg) {
                message.text.push_str(&text);
            }
        }
        self.adopt_run_id(chat_id, item_id, &run_id);
        if self.selected_chat() != Some(chat_id) {
            self.bump_unread(chat_id);
        }
        follow
    }

    /// Records a stream sequence gap and tells the selected session to reload its history.
    fn record_stream_gap(&mut self, chat_id: i64, seq: u64, last_seq: u64) {
        if seq > 0 && seq > last_seq + 1 {
            let dropped = seq - last_seq - 1;
            self.gaps_by_chat.insert(chat_id, dropped);
            if self.selected_chat() == Some(chat_id) {
                self.notice = Some(format!(
                    "Lacuna de {dropped} evento(s) — recarregando histórico…"
                ));
            }
        }
    }

    fn apply_stream_message(
        &mut self,
        chat_id: i64,
        item_id: Option<u64>,
        run_id: String,
        seq: u64,
        text: String,
    ) -> Vec<Job> {
        let follow = Vec::new();
        let Some(live) = self.stream_target(chat_id, item_id, &run_id) else {
            return follow;
        };
        if seq > 0 && live.last_seq > 0 && seq <= live.last_seq {
            return follow;
        }
        if seq > 0 && seq > live.last_seq + 1 {
            let dropped = seq - live.last_seq - 1;
            self.gaps_by_chat.insert(chat_id, dropped);
        }
        if let Some(run) = self.live_runs.get_mut(&chat_id) {
            if run.run_id.is_empty() && !run_id.is_empty() {
                run.run_id = run_id.clone();
            }
            if run.item_id.is_none() && item_id.is_some() {
                run.item_id = item_id;
            }
            if seq > 0 {
                run.last_seq = seq;
            }
            let msg = run.msg;
            if let Some(message) = self.transcript_mut(chat_id).get_mut(msg) {
                message.text = text;
            }
        }
        self.adopt_run_id(chat_id, item_id, &run_id);
        follow
    }

    fn apply_stream_progress(
        &mut self,
        chat_id: i64,
        item_id: Option<u64>,
        run_id: String,
        seq: u64,
        label: String,
    ) -> Vec<Job> {
        let follow = Vec::new();
        let Some(live) = self.stream_target(chat_id, item_id, &run_id) else {
            return follow;
        };
        if seq > 0 && live.last_seq > 0 && seq <= live.last_seq {
            return follow;
        }
        if let Some(run) = self.live_runs.get_mut(&chat_id) {
            if run.run_id.is_empty() && !run_id.is_empty() {
                run.run_id = run_id.clone();
            }
            if seq > 0 {
                run.last_seq = seq;
            }
        }
        self.adopt_run_id(chat_id, item_id, &run_id);
        self.progress_by_chat.insert(chat_id, label);
        follow
    }

    fn apply_stream_gap(
        &mut self,
        chat_id: i64,
        run_id: String,
        seq: u64,
        dropped: u64,
    ) -> Vec<Job> {
        let follow = Vec::new();
        if let Some(live) = self.live_runs.get(&chat_id) {
            if (!live.run_id.is_empty() && run_id != live.run_id)
                || (seq > 0 && seq <= live.last_seq && live.last_seq > 0)
            {
                return follow;
            }
        }
        self.gaps_by_chat.insert(chat_id, dropped);
        if let Some(run) = self.live_runs.get_mut(&chat_id) {
            if run.run_id.is_empty() && !run_id.is_empty() {
                run.run_id = run_id;
            }
            if seq > 0 {
                run.last_seq = run.last_seq.max(seq.saturating_sub(1));
            }
        }
        if self.selected_chat() == Some(chat_id) {
            self.notice = Some(format!(
                "Lacuna de {dropped} evento(s) — histórico atualizado"
            ));
        } else {
            self.notice = Some(format!("Lacuna de {dropped} evento(s) em outra sessão"));
        }
        follow
    }

    fn apply_stream_done(
        &mut self,
        chat_id: i64,
        item_id: Option<u64>,
        run_id: String,
        seq: u64,
    ) -> Vec<Job> {
        let mut follow = Vec::new();
        let Some(live) = self.stream_target(chat_id, item_id, &run_id) else {
            return follow;
        };
        if seq > 0 && live.last_seq > 0 && seq < live.last_seq {
            return follow;
        }
        self.live_runs.remove(&chat_id);
        self.progress_by_chat.remove(&chat_id);
        self.mark_running(chat_id, false);
        let effective = item_id.or(live.item_id);
        self.record_terminal(chat_id, &run_id, effective, "concluiu");
        follow.extend(self.finish_item(chat_id, effective, false));
        // A first turn may have accepted a handoff; refresh its
        // presentation state for this chat only.
        follow.push(Job::ProjectState { chat_id });
        follow
    }

    fn apply_stream_cancelled(
        &mut self,
        chat_id: i64,
        item_id: Option<u64>,
        run_id: String,
    ) -> Vec<Job> {
        let mut follow = Vec::new();
        let live = match self.live_runs.get(&chat_id) {
            Some(_) => match self.stream_target(chat_id, item_id, &run_id) {
                Some(live) => Some(live),
                None => return follow,
            },
            None => {
                if self.correlated_active_item(chat_id, item_id, &run_id).is_none() {
                    return follow;
                }
                None
            }
        };
        let mut effective = item_id;
        if let Some(live) = live {
            self.live_runs.remove(&chat_id);
            effective = effective.or(live.item_id);
            if let Some(message) = self.transcript_mut(chat_id).get_mut(live.msg) {
                if message.text.is_empty() {
                    message.text = "(cancelada)".to_owned();
                } else {
                    message.text.push_str("\n\n_(cancelada)_");
                }
            }
        }
        self.progress_by_chat.remove(&chat_id);
        self.mark_running(chat_id, false);
        self.record_terminal(chat_id, &run_id, effective, "foi cancelada");
        follow.extend(self.finish_item(chat_id, effective, true));
        let pending = self
            .queues
            .get(&chat_id)
            .map(|queue| queue.items.len())
            .unwrap_or(0);
        self.notice = Some(if pending == 0 {
            "Resposta cancelada".to_owned()
        } else {
            format!("Resposta cancelada · {pending} na fila (pausada)")
        });
        follow
    }

    fn apply_stream_failed(
        &mut self,
        chat_id: i64,
        item_id: Option<u64>,
        run_id: String,
        message: String,
        retry: String,
    ) -> Vec<Job> {
        let mut follow = Vec::new();
        let live = match self.live_runs.get(&chat_id) {
            Some(_) => match self.stream_target(chat_id, item_id, &run_id) {
                Some(live) => Some(live),
                None => return follow,
            },
            None => {
                if self.active_items.contains_key(&chat_id)
                    && self.correlated_active_item(chat_id, item_id, &run_id).is_none()
                {
                    return follow;
                }
                None
            }
        };
        if self.loading_chat == Some(chat_id) {
            self.loading_chat = None;
        }
        if let Some(live) = live {
            self.live_runs.remove(&chat_id);
            self.progress_by_chat.remove(&chat_id);
            let selected = self.selected_chat() == Some(chat_id);
            if let Some(message) = self.transcript_mut(chat_id).get_mut(live.msg)
                && message.text.is_empty()
            {
                message.text = "_(sem resposta)_".to_owned();
            }
            self.failed_by_chat.insert(chat_id, live.msg);
            self.last_failed_by_chat.insert(chat_id, retry);
            self.mark_running(chat_id, false);
            self.set_failure_notice(&message, selected);
            let effective = item_id.or(live.item_id);
            self.record_terminal(chat_id, &run_id, effective, "falhou");
            follow.extend(self.finish_item(chat_id, effective, true));
        } else {
            self.progress_by_chat.remove(&chat_id);
            if self.restore_draft_for_chat(chat_id, retry.clone()) {
                self.last_failed_by_chat.insert(chat_id, retry);
            }
            self.set_failure_notice(&message, self.selected_chat() == Some(chat_id));
            self.record_terminal(chat_id, &run_id, item_id, "falhou");
            follow.extend(self.finish_item(chat_id, item_id, true));
        }
        follow
    }

    /// Sets the failure notice, distinguishing the selected session from other sessions.
    fn set_failure_notice(&mut self, message: &str, selected: bool) {
        if selected {
            self.notice = Some(format!("Falhou: {message}"));
        } else {
            self.notice = Some(format!("Falhou em outra sessão: {message}"));
        }
    }

    fn apply_cancel_unconfirmed(
        &mut self,
        chat_id: i64,
        message: String,
    ) -> Vec<Job> {
        let follow = Vec::new();
        if self.selected_chat() == Some(chat_id) {
            self.notice = Some(message);
        } else {
            self.notice = Some(format!("Parada não confirmada em outra sessão: {message}"));
        }
        follow
    }

    fn apply_failed(
        &mut self,
        message: String,
    ) -> Vec<Job> {
        let follow = Vec::new();
        if self.loading_chat.is_some() {
            self.loading_chat = None;
        }
        self.notice = Some(message);
        follow
    }
}
