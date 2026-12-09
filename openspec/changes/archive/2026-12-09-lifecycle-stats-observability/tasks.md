## 0. Repro

- [x] 0.1 Teste de sucesso exige `stats_attempted/stats_ok/stats_ms` bounded — Files: internal/pipeline/lifecycle_stats_telemetry_test.go (create) — Done: o evento `session_lifecycle` contém a metadata e não contém `stats_err` — Verify: go test ./internal/pipeline -run TestApplyLifecycle_StatsSuccessRecordsBoundedMetadata -count=1 — Reqs: specs/long-session-ux/spec.md Scenario: Successful stats record bounded metadata
- [x] 0.2 Teste de falha exige fail-open, `stats_ok=false` e redacção do erro — Files: internal/pipeline/lifecycle_stats_telemetry_test.go (create) — Done: decisão continua, erro cru não aparece na metadata — Verify: go test ./internal/pipeline -run TestApplyLifecycle_StatsFailureIsFailOpenAndRedacted -count=1 — Reqs: specs/long-session-ux/spec.md Scenario: Stats failure is fail-open and redacted
- [x] 0.3 Teste das classes `timeout` e `nil` — Files: internal/pipeline/lifecycle_stats_telemetry_test.go (create) — Done: `stats_err` usa a allowlist — Verify: go test ./internal/pipeline -run TestApplyLifecycle_StatsErrorClasses -count=1 — Reqs: specs/long-session-ux/spec.md Scenario: Stats failure is fail-open and redacted

## 1. Implementação

- [x] 1.1 `enrichLifecycleSignals` devolve telemetria limitada (attempted/ok/ms/err) sem alterar sinais ou decisão — Files: internal/pipeline/session_lifecycle.go (edit) — Done: chamadas em `applyLifecycle`/startup actualizadas; timeout e fail-open intactos — Verify: go test ./internal/pipeline -run 'TestApplyLifecycle_Stats|TestApplyLifecycle_Compact' -count=1
- [x] 1.2 `recordLifecycleDecision` grava a metadata no evento existente — Files: internal/pipeline/session_lifecycle.go (edit) — Done: metadata bounded via `telemetryMetadata`/`boundedTelemetryMetric` — Verify: go test ./internal/pipeline -run TestApplyLifecycle_Stats -count=1

## 2. Documentação e validação

- [x] 2.1 Clarificar na spec e no runbook que UI on-demand e lifecycle são fluxos distintos e fail-open — Files: docs/OBSERVABILITY.md (edit), openspec/specs/long-session-ux/spec.md (sync no archive) — Done: secção de telemetria e requisito A10 — Verify: revisão manual + openspec validate
- [x] 2.2 Correr os gates locais completos — Files: n/a — Done: build, vet, testes short/race do pipeline e OpenSpec passam — Verify: go build ./...; go vet ./...; go test ./... -short; go test -race ./internal/pipeline -short; openspec validate lifecycle-stats-observability --strict — Reqs: n/a
- [ ] 2.3 Deploy no NAS e recolher 24-48h de `stats_ms`/`stats_ok` — Files: n/a — Done: serviço activo; ≥100 turnos com sessão medidos e p50/p95/falhas reportados — Verify: make deploy + query ao runlog — Reqs: n/a
- [ ] 2.4 Decidir optimização com os números (sem optimizar antes) — Files: n/a — Done: decisão registada (fechar ou abrir task de cache/paralelização) — Verify: análise p95/falhas — Reqs: n/a
- [x] 2.5 Promover com PR e merge após aprovação do bump/changelog — Files: n/a — Done: PR aberto e merged; tag criada — Verify: gh pr view + git tag — Reqs: n/a — Resultado 2026-12-09: PR #105 merged; tag v0.59.3 criada e pushed.