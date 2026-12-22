# Tasks

## 1. Guarda de epoch em eventos de conexão (AUR-109)

- [x] 1.1 Remover o terceiro disjuntivo (`!*online && *epoch < self.connection_epoch`) do ramo `Conn` de `accepts_epoch` — Files: `desktop-rune/src/state_reconnect.rs` (edit) — Done: eventos `Conn` com `epoch < connection_epoch` são sempre descartados por `apply_bridge`; os dois primeiros disjuntivos permanecem idênticos — Verify: `cargo test --locked --manifest-path desktop-rune/Cargo.toml state_reconnect` — Reqs: Requirement modificado "Stale Rune events cannot affect a newer run or item"; design D1
- [x] 1.2 Tornar o branch obsoleto de `apply_conn` um no-op puro — Files: `desktop-rune/src/state_reconnect.rs` (edit) — Done: o ramo `epoch < connection_epoch` retorna sem alterar `conn`/`notice`, guardando chamadores diretos (testes) — Verify: `cargo test --locked --manifest-path desktop-rune/Cargo.toml state_reconnect` — Reqs: design D2
- [x] 1.3 Testes determinísticos de offline obsoleto — Files: `desktop-rune/src/state_reconnect_tests.rs` (edit) — Done: três testes novos no padrão `live_dm_state()`: (a) `apply_conn(2, true, …)` + `Conn{epoch: 1, online: false}` ⇒ permanece `Conn::Online`, `notice` inalterado; (b) mesmo epoch com `reconnect_pending` ⇒ permanece `Conn::Connecting`; (c) mesmo epoch sem pending ⇒ `Conn::Offline` com o erro reportado — Verify: `cargo test --locked --manifest-path desktop-rune/Cargo.toml state_reconnect -v` — Reqs: cenários novos do requirement modificado

## 2. Regressão dos contratos existentes

- [x] 2.1 Testes de estado existentes permanecem verdes sem edição — Files: — — Done: os 6 testes de `state_reconnect_tests.rs` passam (invalidação, portaria pending, terminal obsoleto, histórico atrasado, hijack, send durante reconexão) — Verify: `cargo test --locked --manifest-path desktop-rune/Cargo.toml state_reconnect` — Reqs: contrato testado (Context)
- [x] 2.2 Casos de confiabilidade de sessão permanecem verdes — Files: — — Done: `reconnect_boot_reattaches_active_run_once_without_old_epoch_events` passa (attach único, sem vazamento de epoch antigo) — Verify: `cargo test --locked --manifest-path desktop-rune/Cargo.toml session_reliability` — Reqs: contrato testado (Context)
- [x] 2.3 Suíte completa do crate — Files: — — Done: nenhuma falha — Verify: `cargo test --locked --manifest-path desktop-rune/Cargo.toml` e `cargo test --manifest-path desktop-rune/crates/aurelia-ipc/Cargo.toml` (mesmos comandos do job `desktop-rune` do CI) — Reqs: impacto da proposal

## Workflow follow-up

- Bump de versão + entrada em `CHANGELOG.md` apenas com aprovação de Igor (TBD; aguardar OK).
- No apply, validar o fluxo real de reconexão no desktop (queda do NAS → reconnect → estado online correto) antes da promoção a `stable/*`.
