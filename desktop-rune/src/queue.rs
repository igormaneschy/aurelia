//! Composer queue, active-item and resume logic for the Rune client.
//! Extracted from `main.rs` by rune-state-decomposition (task 2.3); behavior
//! unchanged from base 864a76f. UI actions like `send_draft` stay in `main.rs`.

use super::*;

impl State {
    pub(crate) fn next_item_id(&mut self) -> u64 {
        let id = self.next_item_id;
        self.next_item_id += 1;
        id
    }

    pub(crate) fn enqueue(&mut self, chat_id: i64, text: String, attachments: Vec<PathBuf>) -> u64 {
        let id = self.next_item_id();
        self.queues.entry(chat_id).or_default().items.push(QueueItem {
            id,
            chat_id,
            text,
            attachments,
        });
        id
    }

    pub(crate) fn queue_remove(&mut self, chat_id: i64, item_id: u64) -> bool {
        let Some(queue) = self.queues.get_mut(&chat_id) else { return false };
        let before = queue.items.len();
        queue.items.retain(|item| item.id != item_id);
        if queue.items.len() == before {
            return false;
        }
        if queue.items.is_empty() {
            queue.paused = false;
        }
        true
    }

    pub(crate) fn resume_selected_queue(&mut self) {
        let Some(chat_id) = self.selected_chat() else { return };
        let Some(queue) = self.queues.get_mut(&chat_id) else { return };
        if !queue.paused {
            return;
        }
        queue.paused = false;
        self.notice = Some("Fila retomada".into());
        if let Some(job) = self.drain_queue_for(chat_id) {
            self.dispatch(job);
        }
    }

    pub(crate) fn active_matches(&self, chat_id: i64, item_id: Option<u64>) -> bool {
        match item_id {
            Some(id) => self.active_items.get(&chat_id).is_some_and(|active| active.id == id),
            None => true,
        }
    }

    pub(crate) fn clear_active_item(&mut self, chat_id: i64, item_id: Option<u64>) -> Option<ActiveItem> {
        let expected = item_id.or_else(|| self.active_items.get(&chat_id).map(|active| active.id))?;
        let active = self.active_items.get(&chat_id)?;
        if active.id != expected {
            return None;
        }
        let active = self.active_items.remove(&chat_id)?;
        if active.from_queue
            && let Some(queue) = self.queues.get_mut(&chat_id)
            && queue.active == Some(active.id)
        {
            queue.active = None;
        }
        Some(active)
    }

    /// Completes the active send/command and optionally advances or pauses the session queue.
    pub(crate) fn finish_item(&mut self, chat_id: i64, item_id: Option<u64>, pause: bool) -> Vec<Job> {
        let Some(active) = self.clear_active_item(chat_id, item_id) else {
            if pause
                && let Some(queue) = self.queues.get_mut(&chat_id)
                && !queue.items.is_empty()
            {
                queue.paused = true;
            }
            return Vec::new();
        };
        if pause {
            if let Some(queue) = self.queues.get_mut(&chat_id)
                && !queue.items.is_empty()
            {
                queue.paused = true;
            }
            if active.from_queue {
                return Vec::new();
            }
        }
        if !active.from_queue
            && self
                .queues
                .get(&chat_id)
                .is_some_and(|queue| queue.items.is_empty())
        {
            return Vec::new();
        }
        self.drain_queue_for(chat_id).into_iter().collect()
    }

    pub(crate) fn restore_draft_for_chat(&mut self, chat_id: i64, text: String) -> bool {
        if self.selected_chat() == Some(chat_id) {
            if self.draft.text.trim().is_empty() {
                self.draft = TextEdit::new(text);
                self.draft.focused = true;
                return true;
            }
            return false;
        }
        let composer = self.composers.entry(chat_id).or_insert_with(ComposerState::empty);
        if composer.draft.text.trim().is_empty() {
            composer.draft = TextEdit::new(text);
            composer.draft.focused = true;
            return true;
        }
        false
    }

    pub(crate) fn adopt_run_id(&mut self, chat_id: i64, item_id: Option<u64>, run_id: &str) {
        if run_id.is_empty() {
            return;
        }
        if let Some(active) = self.active_items.get_mut(&chat_id)
            && item_id.is_none_or(|id| active.id == id)
        {
            if active.run_id.is_empty() {
                active.run_id = run_id.to_owned();
            }
        }
    }
    /// Dispatches the next pending item of one session queue, marking it active.
    pub(crate) fn drain_queue_for(&mut self, chat_id: i64) -> Option<Job> {
        if self.live.is_none()
            || self.active_items.contains_key(&chat_id)
            || self.live_runs.contains_key(&chat_id)
        {
            return None;
        }
        loop {
            let item = {
                let queue = self.queues.get_mut(&chat_id)?;
                if queue.paused || queue.active.is_some() || queue.items.is_empty() {
                    return None;
                }
                queue.items.remove(0)
            };
            if !self.sessions.iter().any(|session| session.chat_id == chat_id) {
                self.notice = Some("Prompt descartado: a sessão foi fechada".into());
                continue;
            }
            let kind = if item.text.trim_start().starts_with('/') {
                ItemKind::Command
            } else {
                ItemKind::Send
            };
            if let Some(queue) = self.queues.get_mut(&chat_id) {
                queue.active = Some(item.id);
            }
            self.active_items.insert(
                chat_id,
                ActiveItem {
                    id: item.id,
                    kind,
                    from_queue: true,
                    run_id: String::new(),
                },
            );
            if self.selected_chat() == Some(chat_id) {
                self.notice = None;
            }
            if matches!(kind, ItemKind::Send) {
                self.last_user_message_at.insert(chat_id, Some(unix_now()));
            }
            return Some(match kind {
                ItemKind::Command => Job::Command {
                    chat_id,
                    text: item.text,
                    item_id: Some(item.id),
                },
                ItemKind::Send => Job::Send {
                    chat_id,
                    text: item.text,
                    attachments: item.attachments,
                    item_id: Some(item.id),
                },
            });
        }
    }

    /// Applies `LatestRuns`: records the daemon's latest terminal runs, adopts unseen
    /// runs for the selected session and bumps unread otherwise.
    pub(crate) fn apply_latest_runs(&mut self, runs: Vec<(i64, String)>) {
        for (chat_id, run_id) in runs {
            self.latest_terminal_runs.insert(chat_id, run_id.clone());
            match self.seen_runs.get(&chat_id) {
                None => {
                    self.seen_runs.insert(chat_id, run_id);
                }
                Some(seen) if *seen == run_id => {}
                Some(_) => {
                    if self.selected_chat() == Some(chat_id) {
                        self.seen_runs.insert(chat_id, run_id);
                    } else {
                        self.bump_unread(chat_id);
                    }
                }
            }
        }
        self.persist_state();
    }
}
