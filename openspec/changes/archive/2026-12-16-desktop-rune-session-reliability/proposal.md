# Proposal

## Why

P1 · #3, #4, #5 e #6 · Roadmap de 15/12/2026. O Rune mantém uma execução global, adia a abertura de sessões e pode confirmar uma parada sem resposta do daemon. Comandos interrompem a fila e o compositor acompanha a troca de conversa.

## What Changes

Isolar fila e compositor, confirmar cancelamento e restaurar execuções por conversa. Incluir testes Rust na CI.

## Capabilities

### New Capabilities

### Modified Capabilities

- `desktop-session-parity`: Estado do compositor, controle por execução e continuidade da fila no Rune.

## Impact

desktop-rune/src, crates/aurelia-ipc, cmd/aurelia/tui_handler.go e internal/localrun. Complementa desktop-improvements, que mantém a aceitação do produto.
