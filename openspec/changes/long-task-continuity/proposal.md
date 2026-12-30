# Proposal

## Why

Execuções longas do PI SDK são avisadas e, na prática, penalizadas pela contagem de ferramentas: ao atingir 20 e 50 chamadas, o runtime envia aviso ao usuário e `steer` ao modelo pedindo para consolidar (`internal/pipeline/tool_monitoring.go`, limiares de `internal/pipeline/pipeline.go`). Esses avisos interrompem trabalho produtivo e ignoram que o watchdog de liveness (`internal/pipeline/liveness_timeout.go`) já separa atividade produtiva de travamento. Além disso, o teto de segurança é fixo em 30 minutos (`bridgeExecutionTimeout`), não configurável, e cancela execuções produtivas que ainda estão avançando.

O trabalho é apenas de planejamento: o PI SDK continua dono da execução, e Aurelia só observa, avisa e cancela pelos mecanismos existentes.

## What Changes

- **Fase 1 — progresso passivo:** o progresso de ferramentas fica visível (contagem em `/status` e no relatório de progresso), sem `steer` nem aviso por contagem em 20, 50, 100 ou em limiar configurado. Detecção de loop por padrão, watchdog de liveness e cancelamento permanecem.
- **Fase 2 — teto de segurança configurável:** o limite fixo de 30 minutos passa a ser um teto de segurança configurável com padrão de 120 minutos. O watchdog de idle permanece ativo dentro do teto.
- **Fase 3 — refinamento:** reduzir falsos positivos da detecção de loop (padrões legítimos de leitura e edição) e tornar o feedback temporizado e de baixo ruído.
- Cada fase é entregável e revertível sozinha, com testes de regressão próprios.

## Non-goals

- Nenhum plano, orquestrador ou despacho de planos no Aurelia (`decisions/no-planning-mode-or-orchestrator.md`).
- Nenhuma execução de ferramenta ou planejamento fora do turno do PI SDK.
- Não reativar o cálculo de orçamento por agente de `decisions/0016-tool-monitoring-gaps.md` como steer por contagem; o snapshot de ferramentas e o evento `loop_detected` daquela decisão permanecem.

## Capabilities

### New Capabilities

Nenhuma.

### Modified Capabilities

- `long-session-ux`: adiciona requisitos de progresso passivo, teto de segurança configurável e refinamento de loops/feedback. Os requisitos A1, A2 e A6 existentes não mudam de texto nesta change.

## Impact

- `internal/pipeline/tool_monitoring.go` e `tool_monitoring_test.go` (fase 1 e 3).
- `internal/pipeline/pipeline.go` (constantes de limiar e `bridgeExecutionTimeout`) e `internal/config` (nova chave de teto, fase 2).
- `internal/pipeline/liveness_timeout.go` apenas lido; sem mudança de política do watchdog.
- Sem dependências novas, sem mudança de protocolo com o Bridge e sem alteração de `bridge/`.
- Deploy no NAS e promoção só após apply e aprovação de Igor.
