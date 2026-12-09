## Why

AUR-005: o lifecycle recolhe `get-session-stats` antes de cada query interactiva
com sessão existente, mas o custo não é medido e o runlog não regista duração
nem sucesso — só a decisão. A spec `long-session-ux` (A7) descreve apenas a
recolha on-demand de `/usage`/painel TUI, pelo que UI e lifecycle parecem o
mesmo fluxo. Sem baseline, qualquer optimização futura seria especulativa.

## What Changes

- `enrichLifecycleSignals` passa a devolver telemetria limitada da recolha
  (`attempted`, `ok`, `duration_ms`, classe de erro).
- O evento `session_lifecycle` passa a incluir essa metadata, sem criar um
  evento novo por turno.
- Documentar em `docs/OBSERVABILITY.md` e na spec que a recolha por turno do
  lifecycle é distinta da UI on-demand e é fail-open.
- Testes para sucesso, falha fail-open/redigida e classes de erro.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `long-session-ux`: novo requisito A10 sobre observabilidade da recolha por
  turno e distinção face à UI on-demand.

## Impact

`internal/pipeline/session_lifecycle.go`, testes do pipeline e
`docs/OBSERVABILITY.md`. Nenhuma mudança de decisão, timeout ou comportamento
user-facing.