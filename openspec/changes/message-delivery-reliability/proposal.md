# Proposal

## Why

P1 · #2 e #7 · Roadmap de 15/12/2026. Uma falha de envio ainda produz 🎉. Um erro temporário no HTML pode expor marcação e a espera não respeita o cancelamento.

## What Changes

Separar geração e entrega, distinguir falha parcial e permitir recuperar trechos sem repetir o trabalho do agente.

## Capabilities

### New Capabilities

- `telegram-delivery`: Entrega, recuperação e interrupção de respostas em conversas Telegram.

### Modified Capabilities

## Impact

internal/pipeline, internal/telegram, internal/runlog e adaptadores de saída. Depende da correção de concorrência. Cron tem registro próprio.
