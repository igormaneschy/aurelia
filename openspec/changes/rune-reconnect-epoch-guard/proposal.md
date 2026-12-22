# Proposal

## Why

O Rune pode exibir estado "NAS · offline" obsoleto depois que uma conexão nova do bridge já reportou online: `accepts_epoch` aceita eventos `Conn` de epoch mais antigo quando `online=false` (terceiro disjuntivo) e `apply_conn` sobrescreve `conn`/`notice` com `Conn::Offline` para esses eventos. A cláusula é uma hipótese não testada (nenhum teste fixa esse comportamento) que contradiz o contrato testado "Stale Rune events cannot affect a newer run or item" (spec principal `desktop-session-parity`), e é causa plausível de estado de conexão incorreto pós-reconexão.

## What Changes

- Remover a aceitação de eventos `Conn` com epoch obsoleto em `accepts_epoch`: o epoch passa a ser o critério único de recência para estado de conexão.
- Tornar o branch de epoch obsoleto de `apply_conn` um no-op puro (defensivo para chamadores diretos e testes).
- Testes determinísticos: offline obsoleto não sobrescreve online mais novo; offline obsoleto durante `reconnect_pending` mantém `Connecting`; offline de mesmo epoch sem pending continua marcando offline (caminho legítimo de queda).
- **Sem** mudança de protocolo IPC: o bridge continua emitindo `offline(epoch)`/`disconnected_event(epoch)` com o próprio epoch; o app ignora eventos obsoletos.

## Capabilities

### New Capabilities

(nenhuma)

### Modified Capabilities
- `desktop-session-parity`: o requirement "Stale Rune events cannot affect a newer run or item" passa a explicitar eventos `Conn` (estado de conexão) com epoch anterior e ganha cenários para offline obsoleto vs online mais novo.

## Impact

- Código: `desktop-rune/src/state_reconnect.rs` (`accepts_epoch`, `apply_conn`), `desktop-rune/src/state_reconnect_tests.rs` (novos testes).
- Sem alteração: `desktop-rune/src/bridge.rs`, `desktop-rune/src/bridge/reconnect.rs` (emissores de eventos), `desktop-rune/src/main.rs` (`reconnect()`), protocolo IPC.
- Testes existentes que devem permanecer verdes: `state_reconnect_tests.rs` (6 testes) e `bridge/tests/session_reliability_tests/reconnect_cases.rs`.
- Verificação: `cargo test` no workspace `desktop-rune` (crate `aurelia-desktop-rune`).
