# Design

## Context

Ver `proposal.md`. Os limiares de contagem (`toolCallWarningThreshold = 20`, `toolCallCriticalThreshold = 50`) e o `steer` a cada limiar estão em `internal/pipeline/pipeline.go` e `internal/pipeline/tool_monitoring.go`. O watchdog de liveness (`liveness_timeout.go`) e o teto `bridgeExecutionTimeout = 30 min` estão em `pipeline.go`. O PI SDK executa o turno; Aurelia observa eventos e pode enviar `steer`, `follow-up` ou `abort` pelos caminhos existentes.

## Goals / Non-Goals

**Goals:**
- Remover a penalidade por contagem sem remover detecção de loop, watchdog ou cancelamento.
- Tornar o teto de segurança configurável com padrão de 120 minutos.
- Reduzir ruído de feedback sem perder sinal de travamento.

**Non-Goals:**
- Sem plano, orquestrador ou despacho de planos no Aurelia.
- Sem novo protocolo com o Bridge e sem mudança de `bridge/`.
- Sem mudança de política de probe de liveness.

## Decisions

**D1 — Contagem vira progresso, não gatilho.** O `toolCallTracker` continua contando; deixa de chamar `steer` e `sendWarning` por limiar. A contagem alimenta apenas o snapshot de `/status`. Alternativa rejeitada: manter o aviso e aumentar limiares, que apenas adia o mesmo ruído para execuções mais longas.

**D2 — Loop por padrão continua separado.** `loopDetector` mantém o `steer` por padrão de repetição e o evento `loop_detected`. Não é reclassificado como contagem.

**D3 — Teto configurável em `internal/config`.** Nova chave `pipeline.safety_cap_minutes`, padrão 120, limites explícitos (15 a 480), validada na carga. `bridgeExecutionTimeout` vira o padrão de fallback quando a chave está ausente. Alternativa rejeitada: remover o teto, pois ele é a última rede contra travamento invisível.

**D4 — Watchdog não muda.** O teto e o watchdog são independentes: o watchdog continua cancelando por silêncio com probe de liveness; o teto só age se a execução exceder o valor configurado mesmo com atividade.

**D5 — Refinamento de loop por evidência.** A fase 3 reduz falsos positivos (leitura de arquivos distintos) ajustando `detectToolSpiral`/`detectPingPong` com testes de regressão para cada padrão, sem novo heurístico genérico.

## Owners and dependency direction

- `tool_monitoring.go` (`toolCallTracker`, `loopDetector`): owner da contagem e da detecção de loop. Depende apenas de `Output` e do `steer` injetado.
- `pipeline.go`: owner das constantes de limiar e do teto. Lê a configuração injetada; não lê arquivos diretamente.
- `liveness_timeout.go`: owner do watchdog; não é alterado.
- `internal/config`: owner da nova chave e de sua validação.
- Dependência: pipeline → config (apenas leitura de valor validado). Nenhuma dependência nova.

## Risks / Trade-offs

- [Teto de 120 min deixa execuções presas por mais tempo] → mitigação: watchdog de idle continua cancelando por silêncio; teto configurável para reverter.
- [Remover `steer` por contagem reduz a pressão para o modelo consolidar] → mitigação: contagem continua visível em `/status`; loop por padrão continua ativo.
- [Refinamento de loop pode perder um loop real] → mitigação: teste de regressão para repetição idêntica e ping-pong, mantidos.

## Migration Plan

Cada fase é um entregável separado: fase 1 e fase 3 sem mudança de configuração; fase 2 com padrão 120 e chave nova opcional. Rollback: restaurar o limiar anterior ou definir `pipeline.safety_cap_minutes: 30`. Deploy no NAS somente após apply, validação e aprovação explícita.

## Open Questions

Nenhuma bloqueante. Os nomes de chave e limites da fase 2 são decisões desta change (D3) e podem ser revistos antes do apply.
