//! Resource handlers for the Rune client: generated files, project state, models, cron,
//! commands and downloads. Extracted from `main.rs` by rune-state-decomposition (task 2.5);
//! behavior unchanged from base 864a76f. Rendering and visual actions stay in `main.rs`.

use super::*;

impl State {
    pub(crate) fn apply_resource_event(&mut self, event: UiEvent) -> Vec<Job> {
        let mut follow = Vec::new();
        match event {
            UiEvent::ProjectLoaded { chat_id, cwd, model, continuity, .. } => {
                follow.extend(self.apply_project_loaded(chat_id, cwd, model, continuity));
            }
            UiEvent::FileGenerated { chat_id, file } => {
                follow.extend(self.apply_file_generated(chat_id, file));
            }
            UiEvent::FilesLoaded { chat_id, files, .. } => {
                follow.extend(self.apply_files_loaded(chat_id, files));
            }
            UiEvent::ModelsLoaded(models) => {
                follow.extend(self.apply_models_loaded(models));
            }
            UiEvent::CommandDone { chat_id, item_id, text, kind, data, .. } => {
                follow.extend(self.apply_command_done(chat_id, item_id, text, kind, data));
            }
            UiEvent::DownloadProgress { path, bytes } => {
                follow.extend(self.apply_download_progress(path, bytes));
            }
            UiEvent::DownloadDone { path, dest, size } => {
                follow.extend(self.apply_download_done(path, dest, size));
            }
            UiEvent::DownloadFailed { path, message } => {
                follow.extend(self.apply_download_failed(path, message));
            }
            // `apply_bridge` routes only the resource variants here and its grouped
            // pattern is exhaustiveness-checked; anything else is a dispatch bug caught in debug.
            other => {
                debug_assert!(false, "unexpected event routed to apply_resource_event: {other:?}");
                drop(other);
            }
        }
        follow
    }

    fn apply_project_loaded(
        &mut self,
        chat_id: i64,
        cwd: String,
        model: String,
        continuity: Option<ProjectStateContinuity>,
    ) -> Vec<Job> {
        let follow = Vec::new();
        if self.selected_chat() == Some(chat_id) {
            self.project = Some(Project { cwd, model });
        }
        if let Some(continuity) = continuity {
            self.continuity_by_chat.insert(chat_id, continuity);
        } else {
            self.continuity_by_chat.remove(&chat_id);
        }
        follow
    }

    fn apply_file_generated(
        &mut self,
        chat_id: i64,
        file: bridge::FileEntry,
    ) -> Vec<Job> {
        let follow = Vec::new();
        if self.sessions.iter().any(|session| session.chat_id == chat_id) {
            let rows = self.files_by_chat.entry(chat_id).or_default();
            upsert_file_row(
                rows,
                FileRow { name: file.name, path: file.path, size: file.size, mod_time: file.mod_time },
            );
        }
        follow
    }

    fn apply_files_loaded(
        &mut self,
        chat_id: i64,
        files: Vec<bridge::FileEntry>,
    ) -> Vec<Job> {
        let follow = Vec::new();
        // Responses for a chat the user already left are stale: never apply them to
        // the selected conversation or overwrite another session's cards.
        if self.selected_chat() != Some(chat_id) {
            return follow;
        }
        let mut rows = Vec::new();
        for file in files {
            upsert_file_row(
                &mut rows,
                FileRow { name: file.name, path: file.path, size: file.size, mod_time: file.mod_time },
            );
        }
        self.files_by_chat.insert(chat_id, rows);
        follow
    }

    fn apply_models_loaded(
        &mut self,
        models: Vec<ModelEntry>,
    ) -> Vec<Job> {
        let follow = Vec::new();
        self.models = models;
        follow
    }

    fn apply_command_done(
        &mut self,
        chat_id: i64,
        item_id: Option<u64>,
        text: String,
        kind: String,
        data: serde_json::Value,
    ) -> Vec<Job> {
        let mut follow = Vec::new();
        if let Some(id) = item_id
            && !self.active_matches(chat_id, Some(id))
        {
            return follow;
        }
        match kind.as_str() {
            "cron_list" => self.cron_jobs = parse_cron_list(&data),
            "cron_review" => {
                let review = parse_cron_review(&data);
                if review.is_some() || !text.trim().is_empty() {
                    self.transcript_mut(chat_id).push(Msg {
                        user: false,
                        text: text.clone(),
                        review,
                    });
                }
            }
            _ => {
                if !text.trim().is_empty() {
                    self.transcript_mut(chat_id).push(Msg { user: false, text: text.clone(), review: None });
                }
                if kind == "error" {
                    self.notice = Some(text);
                }
                if kind == "model" {
                    follow.push(Job::ProjectState { chat_id });
                }
                if kind == "reset" || kind == "cwd" {
                    self.continuity_by_chat.remove(&chat_id);
                    follow.push(Job::ProjectState { chat_id });
                }
                if kind == "cron_action" {
                    follow.push(Job::Command { chat_id, text: "/cron list".into(), item_id: None });
                }
            }
        }
        if let Some(id) = item_id {
            follow.extend(self.finish_item(chat_id, Some(id), kind == "error"));
        }
        follow
    }

    fn apply_download_progress(
        &mut self,
        path: String,
        bytes: u64,
    ) -> Vec<Job> {
        let follow = Vec::new();
        self.download_bytes.insert(path.clone(), bytes);
        if !self.downloading.contains(&path) {
            self.downloading.push(path);
        }
        follow
    }

    fn apply_download_done(
        &mut self,
        path: String,
        dest: String,
        size: u64,
    ) -> Vec<Job> {
        let follow = Vec::new();
        self.downloading.retain(|entry| entry != &path);
        self.download_bytes.remove(&path);
        self.notice = Some(format!("Salvo em {dest} ({})", human_size(size)));
        follow
    }

    fn apply_download_failed(
        &mut self,
        path: String,
        message: String,
    ) -> Vec<Job> {
        let follow = Vec::new();
        self.downloading.retain(|entry| entry != &path);
        self.download_bytes.remove(&path);
        self.notice = Some(format!("Download falhou: {message}"));
        follow
    }
}

/// Inserts or refreshes one generated file, deduplicating by daemon path.
fn upsert_file_row(rows: &mut Vec<FileRow>, file: FileRow) {
    if let Some(existing) = rows.iter_mut().find(|row| row.path == file.path) {
        *existing = file;
    } else {
        rows.push(file);
    }
}

/// Parses the daemon's `/cron list` payload (`commandresult.CronList`) into rows.
pub(crate) fn parse_cron_list(data: &serde_json::Value) -> Vec<CronRow> {
    let Some(jobs) = data.get("jobs").and_then(|jobs| jobs.as_array()) else {
        return Vec::new();
    };
    jobs.iter()
        .map(|job| {
            let prompt = job["prompt"].as_str().unwrap_or_default().trim();
            let line = prompt.lines().next().unwrap_or_default();
            let title = if line.chars().count() > 48 {
                let head: String = line.chars().take(45).collect();
                format!("{head}...")
            } else {
                line.to_owned()
            };
            CronRow {
                id: job["id"].as_str().unwrap_or_default().to_owned(),
                title: if title.is_empty() { "cron sem prompt".to_owned() } else { title },
                schedule: job["schedule"].as_str().unwrap_or_default().to_owned(),
                active: job["active"].as_bool().unwrap_or(false),
                next: job["next_run_at"].as_str().unwrap_or_default().to_owned(),
                approved: job["approval_recorded"].as_bool().unwrap_or(false),
            }
        })
        .collect()
}

/// Parses the daemon's /cron review payload (commandresult.CronReview). The review card keeps
/// the full job id: it is what the Telegram approval command needs.
pub(crate) fn parse_cron_review(data: &serde_json::Value) -> Option<ReviewCard> {
    let job = data.get("job")?;
    let id = job["id"].as_str().unwrap_or_default().to_owned();
    if id.is_empty() {
        return None;
    }
    Some(ReviewCard {
        id,
        schedule: job["schedule"].as_str().unwrap_or_default().to_owned(),
        prompt: job["prompt"].as_str().unwrap_or_default().to_owned(),
        cwd: job["cwd"].as_str().unwrap_or_default().to_owned(),
        active: job["active"].as_bool().unwrap_or(false),
        last_status: job["last_status"].as_str().unwrap_or_default().to_owned(),
        next_run_at: job["next_run_at"].as_str().unwrap_or_default().to_owned(),
        approved: job["approval_recorded"].as_bool().unwrap_or(false),
    })
}
