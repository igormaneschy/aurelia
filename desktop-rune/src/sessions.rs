//! Session, history, selection, renaming, creation/deletion and continuity logic.
//! Extracted from `main.rs` by rune-state-decomposition (task 2.2); behavior
//! unchanged from base 864a76f. Reconnection stays owned by `state_reconnect.rs`.

use super::*;

impl State {
    /// Parks the current transcript and composer, then restores the target session's.
    pub(crate) fn switch_to(&mut self, id: &str) {
        if self.selected == id {
            return;
        }
        let previous = self.selected_chat();
        let current = std::mem::take(&mut self.messages);
        if let Some(chat) = previous {
            self.by_chat.insert(chat, current);
            let composer = ComposerState {
                draft: std::mem::replace(&mut self.draft, TextEdit::new("")),
                attachments: std::mem::take(&mut self.attachments),
                hist_index: self.hist_index.take(),
                hist_stash: std::mem::take(&mut self.hist_stash),
            };
            self.composers.insert(chat, composer);
        }
        self.selected = id.to_owned();
        self.messages = self
            .selected_chat()
            .and_then(|chat| self.by_chat.remove(&chat))
            .unwrap_or_default();
        if let Some(chat) = self.selected_chat() {
            if let Some(composer) = self.composers.remove(&chat) {
                self.draft = composer.draft;
                self.attachments = composer.attachments;
                self.hist_index = composer.hist_index;
                self.hist_stash = composer.hist_stash;
            } else {
                self.draft = TextEdit::new("");
                self.attachments.clear();
                self.hist_index = None;
                self.hist_stash.clear();
            }
        }
    }

    /// Selecting a session: parks the transcript, clears unread and reloads it live.
    pub(crate) fn select(&mut self, id: &str) {
        commit_renaming(self);
        let changed = self.selected != id;
        self.switch_to(id);
        self.draft.focused = true;
        let selected_chat = self.sessions.iter().find(|session| session.id == id).map(|session| session.chat_id);
        if let Some(chat_id) = selected_chat {
            if let Some(session) = self.sessions.iter_mut().find(|session| session.chat_id == chat_id) {
                session.unread = 0;
                if session.status == Status::Unread {
                    session.status = Status::Idle;
                }
            }
            self.persisted_unread.remove(&chat_id);
            if let Some(run_id) = self.latest_terminal_runs.get(&chat_id).cloned() {
                self.seen_runs.insert(chat_id, run_id);
            }
            self.persist_state();
        }
        if changed
            && self.live.is_some()
            && let Some(chat_id) = self.selected_chat()
        {
            self.loading_chat = Some(chat_id);
            self.dispatch(Job::Open { chat_id });
            self.dispatch(Job::ProjectState { chat_id });
            self.dispatch(Job::FileList { chat_id });
        }
    }

    /// The transcript of `chat_id`: the live vector when selected, otherwise the parked one.
    pub(crate) fn transcript_mut(&mut self, chat_id: i64) -> &mut Vec<Msg> {
        if self.selected_chat() == Some(chat_id) {
            &mut self.messages
        } else {
            self.by_chat.entry(chat_id).or_default()
        }
    }

    pub(crate) fn stop_live(&mut self) {
        let Some(chat_id) = self.selected_chat() else { return };
        if !self.live_runs.contains_key(&chat_id) {
            return;
        }
        let run_id = self
            .live_runs
            .get(&chat_id)
            .map(|run| run.run_id.clone())
            .filter(|run_id| !run_id.is_empty())
            .or_else(|| {
                self.active_items
                    .get(&chat_id)
                    .map(|active| active.run_id.clone())
                    .filter(|run_id| !run_id.is_empty())
            });
        let item_id = self
            .live_runs
            .get(&chat_id)
            .and_then(|run| run.item_id)
            .or_else(|| self.active_items.get(&chat_id).map(|active| active.id));
        self.dispatch(Job::Cancel { chat_id, run_id, item_id });
        self.notice = Some("Solicitando parada…".into());
    }

    pub(crate) fn apply_sessions(&mut self, rows: Vec<SessionRow>) -> Vec<Job> {
        let previous = self.selected_chat();
        let persisted = self.persisted_unread.clone();
        self.sessions = rows
            .into_iter()
            .map(|row| session_from_row(row, &persisted))
            .collect();
        if self.sessions.is_empty() {
            self.selected.clear();
            self.messages.clear();
            self.notice = Some("Nenhuma sessão no daemon".into());
            return Vec::new();
        }
        self.selected = self.resolve_session_target(previous);
        if let Some(chat_id) = self.selected_chat() {
            if let Some(session) = self.sessions.iter_mut().find(|session| session.chat_id == chat_id) {
                session.unread = 0;
                if session.status == Status::Unread {
                    session.status = Status::Idle;
                }
            }
            self.persisted_unread.remove(&chat_id);
            if let Some(run_id) = self.latest_terminal_runs.get(&chat_id).cloned() {
                self.seen_runs.insert(chat_id, run_id);
            }
        }
        self.persist_state();
        self.messages.clear();
        self.live_runs.clear();
        self.progress_by_chat.clear();
        self.failed_by_chat.clear();
        self.last_failed_by_chat.clear();
        self.gaps_by_chat.clear();
        self.loading_chat = None;
        let Some(chat_id) = self.selected_chat() else {
            return Vec::new();
        };
        vec![
            Job::Open { chat_id },
            Job::ProjectState { chat_id },
            Job::FileList { chat_id },
            Job::Models,
            Job::Command { chat_id, text: "/cron list".into(), item_id: None },
        ]
    }

    /// Resolves which session to focus once the session list arrives: the pending focus
    /// request first, then the previously selected chat, then the first session.
    fn resolve_session_target(&mut self, previous: Option<i64>) -> String {
        let focus_target = self.focus_request.and_then(|chat_id| {
            self.sessions
                .iter()
                .find(|session| session.chat_id == chat_id)
                .map(|session| session.id.clone())
        });
        if focus_target.is_some() {
            self.focus_request = None;
        }
        focus_target
            .or_else(|| {
                previous
                    .and_then(|chat| self.sessions.iter().find(|session| session.chat_id == chat))
                    .map(|session| session.id.clone())
            })
            .unwrap_or_else(|| self.sessions[0].id.clone())
    }

    /// Applies a history answer, reconciling it with an active run without duplicating bubbles.
    pub(crate) fn apply_history_for_chat(&mut self, chat_id: i64, rows: Vec<bridge::HistoryRow>) {
        let last_user = rows
            .iter()
            .filter(|row| row.user)
            .filter_map(|row| row.timestamp)
            .max();
        self.last_user_message_at.insert(chat_id, last_user);
        let messages: Vec<Msg> = rows
            .into_iter()
            .map(|row| Msg { user: row.user, text: row.text, review: None })
            .collect();
        let selected = self.selected_chat() == Some(chat_id);
        if let Some(live) = self.live_runs.get(&chat_id).cloned() {
            self.merge_live_history(chat_id, live, messages);
        } else if selected {
            self.messages = messages;
            self.failed_by_chat.remove(&chat_id);
            self.last_failed_by_chat.remove(&chat_id);
        } else {
            self.by_chat.insert(chat_id, messages);
            self.failed_by_chat.remove(&chat_id);
            self.last_failed_by_chat.remove(&chat_id);
        }
        if selected {
            if self.loading_chat == Some(chat_id) {
                self.loading_chat = None;
            }
            self.draft.focused = true;
        }
    }

    /// Merges a history answer into the live transcript of an active run, keeping the
    /// user echo and the assistant bubble consistent with the run's message indices.
    fn merge_live_history(&mut self, chat_id: i64, live: LiveRun, messages: Vec<Msg>) {
        let current = self.transcript_mut(chat_id);
        let assistant_text = current
            .get(live.msg)
            .map(|message| message.text.clone())
            .unwrap_or_default();
        let user_echo = live
            .user_msg
            .and_then(|index| current.get(index))
            .filter(|message| message.user)
            .map(|message| message.text.clone());
        let mut merged = messages;
        let has_user_echo = user_echo.is_some();
        let ends_with_same_user = merged
            .last()
            .is_some_and(|message| message.user && user_echo.as_deref() == Some(message.text.as_str()));
        if let Some(text) = user_echo
            && !ends_with_same_user
            && !merged.last().is_some_and(|message| message.user)
        {
            merged.push(Msg { user: true, text, review: None });
        }
        let user_msg = if merged.last().is_some_and(|message| message.user) {
            Some(merged.len() - 1)
        } else {
            None
        };
        let assistant_idx = merged.len();
        merged.push(Msg { user: false, text: assistant_text, review: None });
        let transcript = self.transcript_mut(chat_id);
        *transcript = merged;
        if let Some(run) = self.live_runs.get_mut(&chat_id) {
            run.msg = assistant_idx;
            run.user_msg = if has_user_echo { user_msg } else { run.user_msg.or(user_msg) };
        }
    }

    /// Applies `HistoryLoaded`, honoring the reconnection discard guard owned by
    /// `state_reconnect.rs`.
    pub(crate) fn apply_history_event(&mut self, chat_id: i64, rows: Vec<bridge::HistoryRow>) {
        if !self.should_discard_history(chat_id) {
            self.apply_history_for_chat(chat_id, rows);
        }
    }

    /// Applies `SessionCreated`: registers the session, switches to it and asks the
    /// daemon to refresh project state and file list.
    pub(crate) fn apply_session_created(&mut self, chat_id: i64, name: String) -> Vec<Job> {
        let mut follow = Vec::new();
        self.continuity_by_chat.remove(&chat_id);
        if !self.sessions.iter().any(|session| session.chat_id == chat_id) {
            self.sessions.push(Session {
                id: format!("c{chat_id}"),
                chat_id,
                title: name,
                subtitle: "0 mensagens".into(),
                detail: String::new(),
                status: Status::Idle,
                unread: 0,
            });
        }
        self.switch_to(&format!("c{chat_id}"));
        self.notice = Some("Sessão criada".into());
        follow.extend([
            Job::Open { chat_id },
            Job::ProjectState { chat_id },
            Job::FileList { chat_id },
        ]);
        follow
    }

    /// Applies `SessionDeleted`: clears every per-chat map, persists, then reselects the
    /// first remaining session or empties the view with a notice.
    pub(crate) fn apply_session_deleted(&mut self, chat_id: i64) -> Vec<Job> {
        let mut follow = Vec::new();
        let was_selected = self.selected_chat() == Some(chat_id);
        self.sessions.retain(|session| session.chat_id != chat_id);
        self.by_chat.remove(&chat_id);
        self.files_by_chat.remove(&chat_id);
        self.composers.remove(&chat_id);
        self.queues.remove(&chat_id);
        self.active_items.remove(&chat_id);
        self.live_runs.remove(&chat_id);
        self.progress_by_chat.remove(&chat_id);
        self.failed_by_chat.remove(&chat_id);
        self.last_failed_by_chat.remove(&chat_id);
        self.gaps_by_chat.remove(&chat_id);
        self.continuity_by_chat.remove(&chat_id);
        self.persisted_unread.remove(&chat_id);
        self.seen_runs.remove(&chat_id);
        self.latest_terminal_runs.remove(&chat_id);
        self.persist_state();
        if was_selected {
            match self.sessions.first().map(|session| session.id.clone()) {
                Some(first) => {
                    self.switch_to(&first);
                    if let Some(target) = self.selected_chat() {
                        follow.extend([
                            Job::Open { chat_id: target },
                            Job::ProjectState { chat_id: target },
                            Job::FileList { chat_id: target },
                        ]);
                    }
                }
                None => {
                    self.selected.clear();
                    self.messages.clear();
                    self.notice = Some("Nenhuma sessão no daemon".into());
                }
            }
        }
        follow
    }

    /// Applies `SessionRenamed`: updates the sidebar title of one session.
    pub(crate) fn apply_session_renamed(&mut self, chat_id: i64, name: String) {
        if let Some(session) = self.sessions.iter_mut().find(|session| session.chat_id == chat_id) {
            session.title = name;
        }
    }
}

pub(crate) fn new_session(s: &mut State) {
    if s.live.is_some() {
        s.dispatch(Job::CreateSession { name: "Nova sessão".into() });
        s.notice = Some("Criando sessão…".into());
        return;
    }
    s.next_id += 1;
    let id = format!("s{}", s.next_id);
    let n = s.sessions.len() + 1;
    s.sessions.push(Session {
        id: id.clone(),
        chat_id: -9_001_000 - s.next_id as i64,
        title: format!("Nova sessão {n}"),
        subtitle: "~/aurelia".into(),
        detail: "agora".into(),
        status: Status::Idle,
        unread: 0,
    });
    s.switch_to(&id);
    s.notice = Some("Nova sessão criada".into());
}

/// Removes a session after confirmation, reusing the live/demo close flows.
pub(crate) fn delete_session(s: &mut State, chat_id: i64) {
    s.confirm_delete = None;
    if s.live.is_some() {
        s.dispatch(Job::DeleteSession { chat_id });
        s.notice = Some("Apagando sessão…".into());
        return;
    }
    if s.sessions.len() <= 1 {
        return;
    }
    let Some(index) = s.sessions.iter().position(|session| session.chat_id == chat_id) else { return };
    let removed = s.sessions.remove(index);
    s.by_chat.remove(&chat_id);
    if s.selected == removed.id {
        if let Some(next) = s.sessions.get(index.min(s.sessions.len() - 1)) {
            let id = next.id.clone();
            s.switch_to(&id);
        } else {
            s.selected.clear();
            s.messages.clear();
        }
    }
    s.notice = Some("Sessão apagada".into());
}

/// Ends a pending sidebar rename: applies the typed title locally and, live,
/// asks the daemon to rename. Idempotent (second call is a no-op) so the editor's
/// own submit and our capture/select commits can all fire safely.
pub(crate) fn commit_renaming(s: &mut State) {
    let Some(id) = s.renaming.take() else { return };
    let title = s.rename.text.trim().to_owned();
    if title.is_empty() {
        return;
    }
    let mut chat_id = None;
    if let Some(x) = s.sessions.iter_mut().find(|x| x.id == id) {
        x.title = title.clone();
        chat_id = Some(x.chat_id);
    }
    if s.live.is_some()
        && let Some(chat_id) = chat_id
    {
        s.dispatch(Job::RenameSession { chat_id, name: title });
    }
}

/// Builds one sidebar session row, folding in any unread count persisted while offline.
fn session_from_row(row: SessionRow, persisted_unread: &HashMap<i64, u32>) -> Session {
    let unread = persisted_unread.get(&row.chat_id).copied().unwrap_or(0);
    Session {
        id: format!("c{}", row.chat_id),
        chat_id: row.chat_id,
        title: row.title,
        subtitle: row.subtitle,
        detail: String::new(),
        status: if row.busy {
            Status::Busy
        } else if unread > 0 {
            Status::Unread
        } else {
            Status::Idle
        },
        unread,
    }
}
