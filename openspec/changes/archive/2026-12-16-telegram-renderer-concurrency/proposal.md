# Proposal

## Why

P0 · #11 · Roadmap de 15/12/2026. O detector de corridas confirmou escritas simultâneas no estado das listas em MarkdownToHTML. A prioridade de execução sobe de P1 para P0 porque o teste de CI falha.

## What Changes

Garantir que conversões simultâneas tenham a mesma saída das conversões isoladas.

## Capabilities

### New Capabilities

- `telegram-formatting`: Formatação determinística de respostas Telegram enviadas simultaneamente.

### Modified Capabilities

## Impact

internal/telegram/markdown*.go e testes de concorrência. Preservar HTML e limites atuais.
