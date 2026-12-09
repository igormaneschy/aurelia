## Context

Ver `proposal.md`. `processRunWithCancel` já inicia o runlog antes de
`applyLifecycle`, e `recordLifecycleDecision` já grava a decisão no run. Os
avisos (`sendLifecycleNotice`, `maybeNudgeLongSession`) usam `SendText`
directamente e não deixam rasto no runlog; os early returns de config
não registam decisão; e o ramo `SkipExecution` em `compaction_lifecycle.go`
marca qualquer skip como `RunFailed`.

## Goals / Non-Goals

**Goals:**

- Deixar no runlog o texto exacto (sanitizado) que o utilizador viu.
- Cobrir decisões de lifecycle em todos os caminhos, incluindo desactivado.
- Distinguir owner perdido de falha de lifecycle.

**Non-Goals:**

- Alterar as mensagens user-facing ou a sua tradução/UX.
- Capturar todas as mensagens do sistema (liveness, follow-ups); o foco é o
  lifecycle.
- Persistir conteúdo vindo do provider; apenas texto estático de lifecycle.

## Decisions

1. **Eventos `PhaseSessionLifecycle` com metadata `{kind,text}`.** O texto é
   sanitizado com `sanitizeForPersistence` e limitado por `telemetryMetadata`.
   Alternativa: novo phase dedicado; rejeitada porque lifecycle já existe e o
   consumidor filtra por `kind`.
2. **Registar só após entrega bem-sucedida.** Se `SendText` falhar, o utilizador
   não viu o aviso; o log/erro já cobre a falha. Alternativa: registar antes do
   envio; rejeitada porque criaria auditoria de mensagens nunca entregues.
3. **`OwnerLost` explícito no resultado.** O ramo de skip consulta o campo e
   fecha como `RunCanceled`/`owner_lost_after_lifecycle`. Alternativa: comparar
   `ErrorMessage == ""`; rejeitada por ser implícita e frágil.
4. **Decisões de config desactivada/missing registadas como info.** O runlog
   passa a explicar porque não houve acção, sem alterar comportamento.

## Risks / Trade-offs

- [Mais eventos por run] → são eventos de lifecycle, fora do orçamento de
  telemetria; cada run ganha no máximo alguns eventos pequenos.
- [Texto de aviso muda e a auditoria antiga fica diferente] → o texto é gravado
  tal como foi entregue, que é precisamente o objectivo.