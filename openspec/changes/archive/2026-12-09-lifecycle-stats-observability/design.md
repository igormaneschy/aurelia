## Context

Ver `proposal.md`. Hoje `enrichLifecycleSignals` chama `GetSessionStats` (15s) e
descarta a duração e o resultado; `recordLifecycleDecision` grava só
`state/action/reason`. O precedente de metadata limitada já existe para
compactação (`telemetryMetadata`, `boundedTelemetryMetric`).

## Goals / Non-Goals

**Goals:**

- Medir a latência e a taxa de falha da recolha por turno sem a alterar.
- Deixar a distinção UI on-demand vs lifecycle explícita na spec e no runbook.
- Manter o fail-open e a redacção existentes.

**Non-Goals:**

- Optimizar/cachear stats antes de ter 24-48h de medição.
- Criar um evento novo por turno.
- Alterar o timeout de 15s, a decisão ou a mensagem de `/usage`.

## Decisions

1. **Reutilizar o evento `session_lifecycle`.** A metadata junta-se à decisão que
   já é gravada uma vez por turno; evita duplicar eventos e mantém a timeline
   simples. Alternativa: evento `lifecycle_stats` separado; rejeitada por
   duplicar volume sem ganho.
2. **Allowlist de erro.** `timeout|bridge_error|nil`; o texto cru continua só no
   journal. Alternativa: guardar `err.Error()` truncado; rejeitada por poder
   conter paths/modelos e violar a fronteira de redacção.
3. **Duração clampada.** `boundedTelemetryMetric` limita `stats_ms`; a medição é
   só à volta da chamada ao bridge, não inclui store nem decisão.
4. **Sem optimização agora.** A decisão de cache/paralelização fica para depois
   de 24-48h de dados (p95 e taxa de falha), conforme AUR-005.

## Risks / Trade-offs

- [Mais metadata por run] → poucos bytes, bounded, e apenas no evento já
  existente.
- [A duração inclui fila/prioridade do bridge] → é exactamente o custo
  percebido pelo turno; a medição separa-o da decisão.