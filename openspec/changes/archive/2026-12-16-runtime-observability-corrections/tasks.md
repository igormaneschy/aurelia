# Tasks

## 1. Regressão e critérios de aceitação

- [x] 1.1 Cobrir consumo conhecido, retomada e histórico legado — Files: `internal/cron/scheduler_test.go` (edit) — Done: dois turnos não equivalem a dois tokens — Verify: `go test -count=1 ./internal/cron` — Reqs: specs/cron-runtime-resilience/spec.md Requirement: Per-execution token units

## 2. Implementação e validação

- [x] 2.1 Conferir contadores do SDK e propagar métricas por execução — Files: `internal/cron/runtime.go` (edit) — Done: 900 de entrada e 100 de saída produzem 1000 sem dupla contagem — Verify: `go test -count=1 ./internal/cron` — Reqs: specs/cron-runtime-resilience/spec.md Requirement: Per-execution token units
- [x] 2.2 Separar turnos, tokens e versão da medição na persistência e leitura — Files: `internal/cron/store_executions.go` (edit) — Done: migração aditiva preserva linhas antigas com consumo desconhecido — Verify: `go test -count=1 ./internal/cron` — Reqs: specs/cron-runtime-resilience/spec.md Requirement: Per-execution token units
- [x] 2.3 Testar saída vazia e distinguir entrega ignorada de sucesso e erro — Files: `internal/cron/delivery_status_test.go` (edit) — Done: histórico mostra motivo e zero envios para saída vazia — Verify: `go test -count=1 ./internal/cron` — Reqs: specs/cron-runtime-resilience/spec.md Requirement: Delivery outcome is separate from execution outcome
- [x] 2.4 Classificar resultado de entrega antes de enviar — Files: `internal/cron/runtime.go` (edit) — Done: erro de execução ainda é comunicado e ausência de destino mantém seu estado — Verify: `go test -count=1 ./internal/cron` — Reqs: specs/cron-runtime-resilience/spec.md Requirement: Delivery outcome is separate from execution outcome
- [x] 2.5 Simular indisponibilidade, rejeição, demora e repetição — Files: `internal/onboarding/onboard_test.go` (edit) — Done: testes independem de Telegram real — Verify: `go test -count=1 ./internal/onboarding` — Reqs: specs/onboarding-validation/spec.md Requirement: Recoverable Telegram validation
- [x] 2.6 Aplicar prazo e cancelamento no prompt e na interface — Files: `internal/onboarding/onboard.go` (edit) — Done: tentativa tardia não sobrescreve edição e campos permanecem — Verify: `go test -count=1 ./internal/onboarding` — Reqs: specs/onboarding-validation/spec.md Requirement: Recoverable Telegram validation

## Workflow follow-up

- Validar com `openspec validate runtime-observability-corrections --strict` e cumprir a revisão e validação ao vivo do projeto antes da promoção.
