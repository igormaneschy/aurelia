## Why

O deferimento de observabilidade do `long-flow-ux-v2` ficou parcialmente
resolvido: o runlog já começa antes de `applyLifecycle`, as decisões de
lifecycle já são registadas e `tool_count`/`duration_ms` já são persistidos.
Falta a captura durável do texto sanitizado das mensagens de lifecycle/status
que o utilizador vê (compactação, rotação, nudge de sessão longa, provider sem
créditos). Sem isso, uma auditoria de UX não consegue reconstruir o que foi
mostrado. A verificação também revelou que uma execução superseded durante o
lifecycle é registada como falha de lifecycle (`RunFailed`), não como
cancelamento.

## What Changes

- Registar no runlog activo o texto sanitizado de cada aviso de lifecycle
  entregue ao utilizador, com `kind` estável (`compact_start`, `compact_failed`,
  `rotate_start`, `rotate_failed`, `rotate_success`, `provider_no_credits`,
  `long_session_nudge`).
- Registar a decisão de lifecycle também nos caminhos `lifecycle disabled` e
  `lifecycle unavailable: missing config`.
- Distinguir owner perdido de falha de lifecycle: a execução superseded é
  fechada como `canceled` (`owner_lost_after_lifecycle`), sem mensagem de erro.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `long-session-ux`: decisões e avisos de lifecycle passam a ser auditáveis no
  runlog.

## Impact

`internal/pipeline/session_lifecycle.go`,
`internal/pipeline/compaction_lifecycle.go` e testes do pipeline.