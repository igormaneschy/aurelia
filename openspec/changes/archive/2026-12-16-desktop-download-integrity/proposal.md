# Proposal

## Why

P0 · #1 · Roadmap de 15/12/2026. O Rune abre o destino antes de receber todos os bytes e pode removê-lo até numa falha anterior ao início.

## What Changes

Preservar o destino em falhas e confirmar a gravação apenas depois de validar a transferência.

## Capabilities

### New Capabilities

### Modified Capabilities

- `desktop-file-downloads`: Integridade e substituição de arquivos baixados pelo desktop.

## Impact

desktop-rune/src/bridge.rs, main.rs e contrato IPC existente. Sem mudança no Telegram.
