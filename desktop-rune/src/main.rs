#![forbid(unsafe_code)]

//! Aurelia desktop client spike (P0), built on Rune.
//! Proves: shell layout (sidebar / tabs / transcript / composer / inspector), fake streaming,
//! Markdown with syntax highlighting and a working composer. No real IPC yet.
//!
//! `cargo run` opens the window.
//! `cargo run -- --snap shot.png --scene session` renders headless
//! (also `--scene streaming`, `--scene inspector`, `--theme light`).

use rune::{
    App, AppSpec, Chrome, Cx, El, Icon, Key, KeyEvent, ScrollSpec, Spring, TextEdit, Tx, col, el, row, text,
};
use rune_kit::shell::{
    self, PaneMotion, PaneState, RowStatus, Sidebar, SidebarPeek, SidebarRow, SidebarSection, SidebarToggle,
    SplitView, TabDragState, TabItem, TabItemStatus, TabOrientation, TabReorder, TabStrip, Toolbar,
};
use rune_kit::{
    Button, ButtonVariant, ControlSize, IconButton, IconButtonVariant, Kit, Loader, Markdown, TextArea,
};

static PLUS: Icon = Icon {
    name: "aurelia-plus",
    view: 16.0,
    body: r#"<path d="M8 3.5V12.5M3.5 8H12.5" stroke="currentColor" stroke-width="1.2" stroke-linecap="round"/>"#,
};
static SEARCH: Icon = Icon {
    name: "aurelia-search",
    view: 16.0,
    body: r#"<circle cx="7" cy="7" r="3.75" stroke="currentColor" stroke-width="1.2" fill="none"/><path d="M10 10L12.75 12.75" stroke="currentColor" stroke-width="1.2" stroke-linecap="round"/>"#,
};
static SLIDERS: Icon = Icon {
    name: "aurelia-sliders",
    view: 16.0,
    body: r#"<path d="M3 5H13M3 11H13" stroke="currentColor" stroke-width="1.2" stroke-linecap="round"/><circle cx="6" cy="5" r="1.6" fill="currentColor"/><circle cx="10.5" cy="11" r="1.6" fill="currentColor"/>"#,
};

const ROW: f32 = 45.0;
const GAP: f32 = 4.0;
/// The transcript column stops growing here, like OpenCode's reading column.
const COLUMN: f32 = 780.0;

const FAKE_ANSWER: &str = r#"## Diagnóstico do hotfix do IPC

O `aurelia-ipc` está serializando o frame **antes** de checar o handshake. Resultado: o daemon responde com erro genérico e o client pinta "desconectado".

Pontos que encontrei:

- O handshake acontece depois do primeiro `write`.
- O timeout de 5 s é menor que o cold start do NAS.
- Falta retry com backoff exponencial.

### Correção sugerida

```rust
async fn handshake(conn: &mut Connection) -> Result<(), IpcError> {
    conn.write(&Hello { version: PROTOCOL }).await?;
    conn.read_timeout(Duration::from_secs(15)).await
}
```

| Etapa | Antes | Depois |
| --- | --- | --- |
| Handshake | depois do write | antes do write |
| Timeout | 5 s | 15 s |
| Retry | nenhum | 3× com backoff |

Quer que eu abra a PR? Veja também a [nota de arquitetura](https://example.com/aurelia/ipc)."#;

#[derive(Clone, Copy, PartialEq)]
enum Status {
    Idle,
    Busy,
    Unread,
}

struct Session {
    id: String,
    title: String,
    subtitle: String,
    /// Relative time shown under the row title ("há 2 h").
    detail: &'static str,
    status: Status,
}

struct Msg {
    user: bool,
    text: String,
}

struct StreamState {
    full: String,
    shown: usize,
    /// Index in `messages` of the assistant message being revealed.
    msg: usize,
}

struct State {
    sidebar: PaneState,
    inspector: PaneState,
    sessions: Vec<Session>,
    selected: String,
    renaming: Option<String>,
    rename: TextEdit,
    messages: Vec<Msg>,
    draft: TextEdit,
    queue: Vec<String>,
    streaming: Option<StreamState>,
    notice: Option<String>,
    tab_drag: TabDragState,
    next_id: usize,
}

fn init() -> State {
    let s = |id: &str, title: &str, subtitle: &str, detail: &'static str, status| Session {
        id: id.into(),
        title: title.into(),
        subtitle: subtitle.into(),
        detail,
        status,
    };
    let sessions = vec![
        s("s1", "DM principal", "~/aurelia", "agora", Status::Unread),
        s("s2", "aurelia — hotfix ipc", "aurelia/ipc", "há 2 h", Status::Busy),
        s("s3", "revisão do backlog", "aurelia", "ontem", Status::Idle),
        s("s4", "ideias desktop", "~/ideias", "há 3 d", Status::Unread),
    ];
    State {
        sidebar: PaneState::new(276.0).range(136.0, 640.0),
        inspector: PaneState::new(300.0).range(240.0, 460.0).collapsed(),
        selected: sessions[0].id.clone(),
        sessions,
        renaming: None,
        rename: TextEdit::new(""),
        messages: vec![
            Msg { user: true, text: "Revisa o hotfix do IPC e me diz o que falta para fechar.".into() },
            Msg { user: false, text: FAKE_ANSWER.to_owned() },
        ],
        draft: TextEdit::new(""),
        queue: Vec::new(),
        streaming: None,
        notice: None,
        tab_drag: TabDragState::new(),
        next_id: 4,
    }
}

fn scene_session(_: &mut State) {}

fn scene_streaming(s: &mut State) {
    s.messages = vec![
        Msg { user: true, text: "Revisa o hotfix do IPC e resume o que falta para fechar.".into() },
        Msg { user: false, text: String::new() },
    ];
    let full = FAKE_ANSWER.to_owned();
    let shown = 150.min(full.chars().count());
    s.messages[1].text = full.chars().take(shown).collect();
    s.streaming = Some(StreamState { full, shown, msg: 1 });
    s.queue = vec!["E depois roda os testes do daemon?".into()];
    s.notice = None;
}

fn scene_inspector(s: &mut State) {
    s.inspector.set_open(true);
}

fn start_streaming(s: &mut State, user_text: String) {
    s.messages.push(Msg { user: true, text: user_text });
    s.messages.push(Msg { user: false, text: String::new() });
    let msg = s.messages.len() - 1;
    s.streaming = Some(StreamState { full: FAKE_ANSWER.to_owned(), shown: 0, msg });
}

/// The one send path: the composer's Enter and the card's Enviar button both land here.
fn send_draft(s: &mut State) {
    let text = s.draft.text.trim().to_owned();
    if text.is_empty() {
        s.notice = Some("Digite uma mensagem".into());
        return;
    }
    if s.streaming.is_some() {
        s.queue.push(text);
        s.draft = TextEdit::new("");
        s.draft.focused = true;
        s.notice = Some("Na fila".into());
        return;
    }
    s.draft = TextEdit::new("");
    s.draft.focused = true;
    s.notice = None;
    start_streaming(s, text);
}

/// One streaming tick: reveal ~3 more chars, or finish and drain one queued prompt.
fn tick(s: &mut State) -> bool {
    let Some(st) = s.streaming.as_ref() else { return false };
    let (msg, shown) = (st.msg, st.shown);
    let total = st.full.chars().count();
    let full = st.full.clone();
    if shown < total {
        let next = (shown + 3).min(total);
        let prefix: String = full.chars().take(next).collect();
        if let Some(m) = s.messages.get_mut(msg) {
            m.text = prefix;
        }
        if let Some(st) = s.streaming.as_mut() {
            st.shown = next;
        }
        return true;
    }
    s.streaming = None;
    if !s.queue.is_empty() {
        let text = s.queue.remove(0);
        start_streaming(s, text);
    }
    true
}

fn poll(s: &mut State, _: f64, _: &mut Tx) -> bool {
    tick(s)
}

fn open_link(s: &mut State, url: &str) {
    let allowed = url.starts_with("https://") || url.starts_with("http://") || url.starts_with("mailto:");
    s.notice = Some(if allowed { format!("Abrindo link: {url}") } else { format!("Link bloqueado: {url}") });
}

fn new_session(s: &mut State) {
    s.next_id += 1;
    let id = format!("s{}", s.next_id);
    let n = s.sessions.len() + 1;
    s.sessions.push(Session {
        id: id.clone(),
        title: format!("Nova sessão {n}"),
        subtitle: "~/aurelia".into(),
        detail: "agora",
        status: Status::Idle,
    });
    s.selected = id;
    s.notice = Some("Nova sessão criada".into());
}

fn session_row(s: &State, i: usize, k: &Kit) -> El {
    let session = &s.sessions[i];
    let id = session.id.clone();
    let mut r = SidebarRow::new(session.title.clone())
        .height(ROW)
        .subtitle(session.subtitle.clone())
        .detail(session.detail)
        .selected(s.selected == session.id)
        .on_select({
            let id = id.clone();
            move |s: &mut State, _| s.selected = id.clone()
        })
        .on_close({
            let id = id.clone();
            move |s: &mut State, _| s.sessions.retain(|x| x.id != id)
        })
        .on_double_click({
            let id = id.clone();
            move |s: &mut State, _| {
                let title = s.sessions.iter().find(|x| x.id == id).map(|x| x.title.clone()).unwrap_or_default();
                s.rename = TextEdit::new(title);
                s.rename.anchor = 0;
                s.rename.focused = true;
                s.renaming = Some(id.clone());
            }
        });
    match session.status {
        Status::Busy => r = r.status(RowStatus::Busy),
        Status::Unread => r = r.status(RowStatus::Unread),
        Status::Idle => {}
    }
    if s.renaming.as_deref() == Some(session.id.as_str()) {
        r = r.renaming(
            &s.rename,
            |s: &mut State| &mut s.rename,
            |s: &mut State, _| {
                let (id, title) = (s.renaming.take(), s.rename.text.trim().to_owned());
                if let Some(x) = s.sessions.iter_mut().find(|x| Some(&x.id) == id.as_ref()).filter(|_| !title.is_empty()) {
                    x.title = title;
                }
            },
            |s: &mut State, _| s.renaming = None,
        );
    }
    r.build(k).key(session.id.clone())
}

fn sidebar(s: &State, k: &Kit) -> El {
    let footer = col()
        .w_full()
        .gap(4.0)
        .child(
            SidebarRow::new("Ajustes")
                .icon(&SLIDERS)
                .height(32.0)
                .on_select(|s: &mut State, _| s.inspector.toggle())
                .build(k)
                .key("settings"),
        )
        .child(
            row()
                .w_full()
                .px(8.0)
                .py(6.0)
                .gap(6.0)
                .center_y()
                .child(el().size(6.0, 6.0).radius(3.0).fill(k.c.success.fg))
                .child(text("NAS · conectado".to_owned()).font(k.ty.small).color(k.c.text_faint)),
        );
    let mut sb = Sidebar::new()
        .label("Sessões")
        .inset(0.0)
        .header_gap(4.0)
        .header_padding(0.0, 16.0)
        .row_gap(GAP)
        .header(
            SidebarRow::new("Nova sessão")
                .icon(&PLUS)
                .detail("⌘N")
                .height(32.0)
                .on_select(|s: &mut State, _| new_session(s))
                .build(k)
                .key("new"),
        )
        .header(
            SidebarRow::new("Buscar")
                .icon(&SEARCH)
                .detail("⌘K")
                .height(32.0)
                .on_select(|s: &mut State, _| s.notice = Some("Busca global chega no P1/P2".into()))
                .build(k)
                .key("search"),
        )
        .footer(footer);
    // The first session is pinned; the rest live under "Sessões". Rows keep their real index.
    let pinned: Vec<El> = (0..s.sessions.len().min(1)).map(|i| session_row(s, i, k)).collect();
    let rest: Vec<El> = (1..s.sessions.len()).map(|i| session_row(s, i, k)).collect();
    if !pinned.is_empty() {
        sb = sb.section(SidebarSection::new("Fixadas").rows(pinned));
    }
    if !rest.is_empty() {
        sb = sb.section(SidebarSection::new("Sessões").rows(rest));
    }
    sb.build(k)
}

// ---------------------------------------------------------------- tabs

fn tab_status(status: Status) -> Option<TabItemStatus> {
    match status {
        Status::Busy => Some(TabItemStatus::Busy),
        Status::Unread => Some(TabItemStatus::Unread),
        Status::Idle => None,
    }
}

fn tab_select(s: &mut State, id: &str, _: &mut Tx) {
    s.selected = id.to_owned();
}

fn tab_close(s: &mut State, id: &str, _: &mut Tx) {
    if s.sessions.len() <= 1 {
        return;
    }
    let Some(i) = s.sessions.iter().position(|x| x.id == id) else { return };
    s.sessions.remove(i);
    if s.selected == id {
        s.selected = s.sessions[i.min(s.sessions.len() - 1)].id.clone();
    }
}

fn tab_reorder(s: &mut State, r: TabReorder, _: &mut Tx) {
    if r.from >= s.sessions.len() || r.to >= s.sessions.len() || r.from == r.to {
        return;
    }
    let moved = s.sessions.remove(r.from);
    s.sessions.insert(r.to, moved);
}

fn tab_strip(s: &State, k: &Kit, width: Option<f32>) -> El {
    let items: Vec<TabItem<State>> = s
        .sessions
        .iter()
        .map(|x| {
            TabItem::new(x.id.as_str(), x.title.as_str())
                .icon(&rune_theme_opencode::icons::COMMENT)
                .status(tab_status(x.status))
        })
        .collect();
    let strip = TabStrip::new("sessions", TabOrientation::Horizontal)
        .tabs(items)
        .active(Some(s.selected.as_str()))
        .viewport_width(width)
        .drag_state(&s.tab_drag, |s: &mut State| &mut s.tab_drag)
        .close_icon(&rune_theme_opencode::icons::XMARK_SMALL)
        .on_select(tab_select)
        .on_close(tab_close)
        .on_reorder(tab_reorder)
        .build(k);
    row().w_full().px(12.0).py(8.0).h(40.0).center_y().child(strip)
}

// ---------------------------------------------------------------- transcript

fn message_label(label: &str, k: &Kit) -> El {
    text(label.to_owned()).font(k.ty.small_medium).color(k.c.text_faint)
}

fn user_block(m: &Msg, k: &Kit) -> El {
    col()
        .w_full()
        .padding(12.0)
        .radius(k.radius.md)
        .fill(k.c.layer_01)
        .border(1.0, k.c.border_weak)
        .child(text(m.text.clone()).font(k.ty.body).color(k.c.text_base).wrap())
}

fn assistant_block(m: &Msg, i: usize, k: &Kit) -> El {
    Markdown::new(m.text.clone()).on_link(open_link).build(k).key(format!("md-{i}"))
}

fn copy_button(text: String, k: &Kit) -> El {
    IconButton::new(k.glyph.copy)
        .variant(IconButtonVariant::GhostMuted)
        .label("Copiar resposta")
        .on_press(move |s: &mut State, tx: &mut Tx| {
            tx.copy(text.clone());
            s.notice = Some("Copiado".into());
        })
        .build(k)
        .key("copy-answer")
}

fn message_block(m: &Msg, i: usize, last_assistant: Option<usize>, k: &Kit) -> El {
    let mut block = col()
        .w_full()
        .gap(6.0)
        .child(message_label(if m.user { "Você" } else { "Aurelia" }, k));
    if m.user {
        block = block.child(user_block(m, k));
    } else {
        block = block.child(assistant_block(m, i, k));
        if Some(i) == last_assistant && !m.text.is_empty() {
            block = block.child(row().w_full().child(copy_button(m.text.clone(), k)));
        }
    }
    block
}

fn transcript(s: &State, k: &Kit) -> El {
    let last_assistant = s.messages.iter().rposition(|m| !m.user);
    let column = s.messages.iter().enumerate().fold(
        col().w_full().max_w(COLUMN).min_w(0.0).gap(18.0),
        |c, (i, m)| c.child(message_block(m, i, last_assistant, k)),
    );
    col()
        .key("transcript")
        .w_full()
        .grow(1.0)
        .shrink()
        .min_h(0.0)
        .padding(24.0)
        .items_center()
        .scroll(ScrollSpec { stick_bottom: true })
        .child(column)
}

fn queue_strip(s: &State, k: &Kit) -> El {
    s.queue.iter().fold(col().w_full().gap(2.0), |c, q| {
        c.child(text(format!("Na fila: {q}")).font(k.ty.small).color(k.c.text_muted).wrap())
    })
}

// ---------------------------------------------------------------- composer

fn composer(s: &State, k: &Kit) -> El {
    let field = TextArea::new(&s.draft)
        .auto_grow(1, 5)
        .plain()
        .width(None)
        .placeholder("Mensagem para a Aurelia… (Enter envia · Shift+Enter quebra linha)")
        .on_edit(|s: &mut State| &mut s.draft)
        .on_key_preview(|s: &mut State, ev: &KeyEvent, _: &mut Tx| {
            if ev.key == Key::Enter && !ev.mods.shift {
                send_draft(s);
                return true;
            }
            false
        })
        .build(k)
        .key("composer-field");
    let attach = Button::new("Anexar")
        .variant(ButtonVariant::Ghost)
        .on_press(|s: &mut State| s.notice = Some("Anexos via IPC chegam no P1".into()))
        .build(k)
        .key("attach");
    let model = Button::new("modelo · fake")
        .variant(ButtonVariant::Ghost)
        .on_press(|s: &mut State| s.notice = Some("Trocar de modelo chega no P1".into()))
        .build(k)
        .key("model");
    let submit = Button::new("Enviar")
        .variant(ButtonVariant::Contrast)
        .on_press(|s: &mut State| send_draft(s))
        .build(k)
        .key("send");
    let actions = row()
        .w_full()
        .gap(6.0)
        .center_y()
        .child(attach)
        .child(model)
        .child(el().grow(1.0))
        .child(submit);
    let card = col()
        .w_full()
        .padding(10.0)
        .gap(8.0)
        .radius(k.radius.lg)
        .fill(k.c.layer_01)
        .border(1.0, k.c.border_base)
        .child(field)
        .child(actions);
    let mut inner = col().w_full().max_w(COLUMN).min_w(0.0).gap(8.0);
    if !s.queue.is_empty() {
        inner = inner.child(queue_strip(s, k));
    }
    inner = inner.child(card);
    if let Some(n) = &s.notice {
        inner = inner.child(text(n.clone()).font(k.ty.small).color(k.c.text_muted).wrap());
    }
    col().w_full().padding(16.0).items_center().child(inner).key("composer")
}

// ---------------------------------------------------------------- inspector

fn project_field(k: &Kit, label: &str, value: &str) -> El {
    col()
        .gap(2.0)
        .child(text(label.to_owned()).font(k.ty.small).color(k.c.text_faint))
        .child(text(value.to_owned()).font(k.ty.ui).color(k.c.text_base).wrap())
}

fn generated_row(name: &str, k: &Kit) -> El {
    row()
        .w_full()
        .py(4.0)
        .gap(8.0)
        .center_y()
        .justify_between()
        .child(text(name.to_owned()).font(k.ty.small).color(k.c.text_muted))
        .child(
            Button::new("Baixar")
                .variant(ButtonVariant::Ghost)
                .on_press(|s: &mut State| s.notice = Some("Download via IPC chega no P1".into()))
                .build(k),
        )
}

fn inspector(s: &State, k: &Kit) -> El {
    let _ = s;
    col()
        .key("inspector")
        .w_full()
        .padding(16.0)
        .gap(14.0)
        .child(text("Detalhes".to_owned()).font(k.ty.ui_medium).color(k.c.text_base))
        .child(text("Projeto".to_owned()).font(k.ty.small_medium).color(k.c.text_muted))
        .child(project_field(k, "cwd", "/Users/igormaneschy/aurelia"))
        .child(project_field(k, "modelo", "claude-opus-4.5 (fake)"))
        .child(project_field(k, "ambiente", "NAS · systemd user unit"))
        .child(text("Arquivos gerados".to_owned()).font(k.ty.small_medium).color(k.c.text_muted))
        .child(generated_row("patch-ipc.diff", k))
        .child(generated_row("relatorio-hotfix.md", k))
        .child(text("Cron".to_owned()).font(k.ty.small_medium).color(k.c.text_muted))
        .child(text("diário · 09:00 · resumo do backlog".to_owned()).font(k.ty.small).color(k.c.text_muted))
}

fn toolbar(s: &State, k: &Kit) -> Toolbar {
    let title = s.sessions.iter().find(|x| x.id == s.selected).map_or("", |x| x.title.as_str());
    let mut trailing = row().gap(8.0).center_y();
    if s.streaming.is_some() {
        trailing = trailing.child(
            row()
                .gap(6.0)
                .center_y()
                .px(8.0)
                .py(4.0)
                .radius(k.radius.md)
                .fill(k.c.layer_01)
                .child(Loader::new().size(12.0).build(k))
                .child(text("Aurelia trabalhando…".to_owned()).font(k.ty.small).color(k.c.text_muted)),
        );
    }
    trailing = trailing.child(
        IconButton::new(&shell::INSPECTOR)
            .variant(IconButtonVariant::GhostMuted)
            .expanded(s.inspector.is_open())
            .label(if s.inspector.is_open() { "Esconder inspector" } else { "Mostrar inspector" })
            .on_press(|s: &mut State| s.inspector.toggle())
            .build(k)
            .key("inspector-toggle"),
    );
    Toolbar::new().title(title).trailing(trailing)
}

fn view(s: &State, cx: &mut Cx<State>) -> El {
    let k = rune_theme_opencode::kit(cx.system_dark());
    let main = col()
        .w_full()
        .h_full()
        .child(tab_strip(s, k, cx.layout_size("sessions").map(|z| z[0]).or(Some(640.0))))
        .child(transcript(s, k))
        .child(composer(s, k));
    let unread = s.sessions.iter().any(|x| x.status == Status::Unread);
    SplitView::new(main)
        .sidebar(&s.sidebar, |s: &mut State| &mut s.sidebar, sidebar(s, k))
        .inspector(&s.inspector, |s: &mut State| &mut s.inspector, inspector(s, k))
        .toolbar(toolbar(s, k))
        .titlebar_inset(cx.titlebar_inset())
        .frame_inset(8.0)
        .toolbar_in_panel()
        .sidebar_padding(18.0, 10.0)
        .sidebar_toggle(
            SidebarToggle::new()
                .size(ControlSize::Large)
                .past_lights(16.0)
                .edge(18.0)
                .gap(4.0)
                .in_header()
                .unread(unread),
        )
        .pane_motion(PaneMotion::new().spring(Spring::new(0.3, 0.0)).scale_with_width(480.0, 0.15, 0.3).fade_tail(0.15))
        .sidebar_peek(
            SidebarPeek::new()
                .edge(16.0, ms(40))
                .toggle_delay(ms(80))
                .below(56.0)
                .hold(15.0, ms(100))
                .spring(Spring::new(0.18, 0.0)),
        )
        .reduced_motion(cx.is_reduced_motion())
        .build(k)
}

fn ms(n: u64) -> std::time::Duration {
    std::time::Duration::from_millis(n)
}

fn on_key(s: &mut State, ev: &KeyEvent, _: &mut Tx) -> bool {
    if shell::is_sidebar_toggle(ev) {
        s.sidebar.toggle();
        return true;
    }
    if ev.is_command('i') && ev.mods.alt {
        s.inspector.toggle();
        return true;
    }
    if ev.is_command('n') {
        new_session(s);
        return true;
    }
    if ev.is_command('k') {
        s.notice = Some("⌘K: palette no P2".into());
        return true;
    }
    false
}

fn main() {
    let chrome = Chrome { full_size_content: true, traffic_lights: Some((16.0, 25.0)), drag_regions: true };
    let spec = AppSpec {
        scenes: &[("session", scene_session), ("streaming", scene_streaming), ("inspector", scene_inspector)],
        fonts: rune_theme_opencode::FONTS,
        families: rune_theme_opencode::FAMILIES,
        poll: Some(poll),
        on_key: Some(on_key),
        ..AppSpec::new("Aurelia", (1180.0, 780.0), init, view)
    };
    App::new(spec).chrome(chrome).run();
}

#[cfg(test)]
mod tests {
    use super::*;
    use rune::{Env, Runtime};

    #[test]
    fn renders_and_finishes_the_stream_across_a_queued_prompt() {
        let env = Env { system_dark: true, scale: 2.0 };
        let mut rt = Runtime::new(init(), view, (1180.0, 780.0), env);
        rt.frame(0.0);
        assert!(!rt.elements().is_empty(), "the shell draws elements");

        let mut s = init();
        start_streaming(&mut s, "primeira".to_owned());
        s.queue.push("segunda".to_owned());
        for _ in 0..100_000 {
            if !tick(&mut s) {
                break;
            }
        }
        assert!(s.streaming.is_none());
        assert!(s.queue.is_empty());
        assert_eq!(s.messages.last().map(|m| m.text.as_str()), Some(FAKE_ANSWER));
    }

    #[test]
    fn the_streaming_scene_draws_with_the_partial_answer() {
        let env = Env { system_dark: true, scale: 2.0 };
        let mut s = init();
        scene_streaming(&mut s);
        let mut rt = Runtime::new(s, view, (1180.0, 780.0), env);
        rt.frame(0.0);
        assert!(!rt.elements().is_empty());
    }

    #[test]
    fn the_inspector_scene_opens_the_pane() {
        let mut s = init();
        scene_inspector(&mut s);
        assert!(s.inspector.is_open());
    }
}
