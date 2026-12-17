# Proposal

## Why

AUR-103 · achado estático sobre `get-session-stats`: o chamador Go aplica timeout de 15 s, mas o proxy só encaminha cancelamento para `query`, deixando o handler TS continuar a criar/vincular sessão temporária. No TS, `createPiSession` serializa criações com `piSessionLock`; sem cancelamento e sem prova de liberação do lock em todos os caminhos, uma coleta lenta/falha pode reter a serialização e atrasar consultas seguintes. O desenho deve validar concorrência e liberação, sem impor cache de stats.

## What Changes

- Fazer o timeout/cancelamento Go de `get-session-stats` retornar prontamente sem aguardar acknowledgement, sinalizar cancelamento assíncrono ao pedido TS, impedir trabalho novo e descartar resultados tardios e a sessão temporária quando a etapa PI não abortável terminar.
- Garantir que `piSessionLock` seja adquirido e libertado em `finally` em sucesso, erro e cancelamento, e que a criação concorrente progrida sem deadlock; não prometer interrupção síncrona de uma criação PI em curso.
- Adicionar testes Go/TS para timeout/cancelamento sem ack, trabalho novo bloqueado, resultado tardio descartado, falha na criação, liberação do lock e concorrência entre query e stats.
- Não adicionar cache de estatísticas, sessão temporária persistente ou mudança no contrato de resposta do comando.

## Capabilities

### New Capabilities

### Modified Capabilities

- `pi-sdk-bridge`: cancelamento de `get-session-stats` e serialização/liberação de criação de sessão PI.

## Impact

`bridge/index.ts` (e bundle/fallback gerados), `internal/bridge/bridge.go`, `internal/pipeline/session_lifecycle.go` apenas se o chamador precisar ajustar o contexto, testes `bridge/*.test.ts` e `internal/bridge/*_test.go`. Sem mudança no protocolo público nem cache.