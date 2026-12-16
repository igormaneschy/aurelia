# Tasks

## 1. Regressão e critérios de aceitação

- [ ] 1.1 Injetar falhas antes do envio e na segunda de três partes — Files: `internal/pipeline/result_event_test.go` (edit) — Done: testes detectam confirmação indevida e repetição do agente — Verify: `go test -race ./internal/pipeline ./internal/telegram ./internal/runlog` — Reqs: specs/telegram-delivery/spec.md Requirement: Delivery confirmation and recovery

## 2. Implementação e validação

- [ ] 2.1 Testar e classificar erros de formato, espera e cancelamento — Files: `internal/telegram/output.go` (edit) — Done: prazo respeitado, texto limpo e tópico mantido — Verify: `go test -race -count=3 ./internal/telegram` — Reqs: specs/telegram-delivery/spec.md Requirement: Transient failures preserve formatting
- [ ] 2.2 Propagar resultado parcial e contexto por transporte e pipeline — Files: `internal/pipeline/pipeline.go` (edit) — Done: nenhuma reação de sucesso em entrega incompleta — Verify: `go test ./...` — Reqs: specs/telegram-delivery/spec.md Requirement: Delivery confirmation and recovery
- [ ] 2.3 Persistir estado, último índice confirmado e motivo — Files: `internal/runlog/store_sqlite.go` (edit) — Done: leitura após reinício distingue geração de entrega — Verify: `go test -race ./internal/pipeline ./internal/telegram ./internal/runlog` — Reqs: specs/telegram-delivery/spec.md Requirement: Delivery confirmation and recovery
- [ ] 2.4 Oferecer recuperação pelo status com escopo, expiração e limite de memória — Files: `internal/telegram/commands.go` (edit) — Done: confirmar incerteza, recusar outro escopo e retomar sem duplicar — Verify: Simular falha parcial, reenvio no mesmo tópico, troca de usuário, expiração e reinício; conferir chamadas do agente e IDs enviados — Reqs: specs/telegram-delivery/spec.md Requirement: Delivery confirmation and recovery

## Workflow follow-up

- Validar com `openspec validate message-delivery-reliability --strict` e cumprir a revisão e validação ao vivo do projeto antes da promoção.
