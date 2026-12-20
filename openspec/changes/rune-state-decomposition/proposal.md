# Proposal

## Why

O método `State::apply_bridge` em `desktop-rune/src/main.rs` mistura sessões, histórico, fila, streaming, arquivos, comandos, notificações e downloads no mesmo switch. A complexidade dificulta revisar e testar correções de sessão, mas este trabalho é uma refatoração estrutural sem mudança de comportamento observável. A implementação ocorre depois de `continuity-correctness` (AUR-106): os eventos, campos e contratos preservados são os já estabilizados por essa change, não a base anterior. Métricas, distinguidas: na base histórica v0.69.0 (`9c017f0`) o `apply_bridge` tinha 547 linhas e CCN 174; na base atual `864a76f` (já pós-AUR-106/107) ele ocupa 503 linhas. A decomposição parte desta versão atual; 547 linhas/CCN 174 é a medição histórica de `9c017f0` e não descreve a base atual.

## What Changes

- Separar a aplicação de eventos do Rune em módulos coesos de estado, sessões, fila, streaming/eventos e recursos (arquivos/projeto/comandos/downloads), mantendo `apply_bridge` apenas como despacho fino.
- Preservar integralmente os contratos da base após `continuity-correctness` (AUR-106) para sessão, fila, cancelamento, reconexão, notificações, arquivos e downloads, incluindo os eventos e assinaturas estabilizados nessa change, com os testes existentes como regressão.
- Adicionar testes de fronteira para o despacho e para os módulos extraídos antes da decomposição.
- Não alterar o protocolo IPC, o worker `bridge.rs`, o formato do estado persistido ou a UI.

## Capabilities

### New Capabilities

### Modified Capabilities

- `desktop-session-parity`: decomposição do estado do Rune preserva o comportamento observável das sessões e filas.

## Impact

`desktop-rune/src/main.rs` e novos módulos irmãos em `desktop-rune/src/` (por exemplo `state.rs`, `sessions.rs`, `queue.rs`, `events.rs`), testes Rust. Depende de `continuity-correctness` (AUR-106) concluída antes da decomposição. Sem alteração de `bridge.rs`, `Cargo.toml` ou protocolo.