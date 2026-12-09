## 0. Repro

- [x] 0.1 Teste que exige o aviso de compactação no runlog com texto sanitizado — Files: internal/pipeline/session_lifecycle_telemetry_test.go (edit) — Done: o teste falha sem o evento `notice=compact_start` — Verify: go test ./internal/pipeline -run TestApplyLifecycle_CompactRecordsLifecycleNotice -count=1 — Reqs: specs/long-session-ux/spec.md Scenario: Delivered lifecycle notice is recorded
- [x] 0.2 Teste que exige decisão registada com lifecycle desactivado — Files: internal/pipeline/session_lifecycle_telemetry_test.go (edit) — Done: o evento contém `lifecycle disabled` — Verify: go test ./internal/pipeline -run TestApplyLifecycle_DisabledRecordsDecision -count=1 — Reqs: specs/long-session-ux/spec.md Scenario: Decision is recorded for every run
- [x] 0.3 Teste que exige `OwnerLost` quando o run foi superseded — Files: internal/pipeline/session_lifecycle_telemetry_test.go (edit) — Done: `SkipExecution` + `OwnerLost` verdadeiros — Verify: go test ./internal/pipeline -run TestApplyLifecycle_OwnerLostReportsOwnerLost -count=1 — Reqs: specs/long-session-ux/spec.md Scenario: Superseded run is not a lifecycle failure
- [x] 0.4 Teste que exige o nudge de sessão longa no runlog — Files: internal/pipeline/session_lifecycle_telemetry_test.go (edit) — Done: evento `kind=long_session_nudge` com o texto entregue — Verify: go test ./internal/pipeline -run TestMaybeNudgeLongSessionRecordsNotice -count=1 — Reqs: specs/long-session-ux/spec.md Scenario: Delivered lifecycle notice is recorded

## 1. Implementação

- [x] 1.1 Adicionar `recordLifecycleNotice` e registar os avisos de compactação/rotação/provider sem créditos após entrega bem-sucedida — Files: internal/pipeline/session_lifecycle.go (edit) — Done: cada `sendLifecycleNotice` grava `kind`+`text` sanitizados no run activo — Verify: go test ./internal/pipeline -run TestApplyLifecycle_CompactRecordsLifecycleNotice -count=1
- [x] 1.2 Registar a decisão nos early returns de config ausente/desactivada e passar ownership ao nudge — Files: internal/pipeline/session_lifecycle.go (edit) — Done: decisões de config ficam no runlog; nudge grava `long_session_nudge` — Verify: go test ./internal/pipeline -run 'TestApplyLifecycle_DisabledRecordsDecision|TestMaybeNudgeLongSessionRecordsNotice' -count=1
- [x] 1.3 Distinguir owner perdido de falha de lifecycle no ramo `SkipExecution` — Files: internal/pipeline/session_lifecycle.go, internal/pipeline/compaction_lifecycle.go (edit) — Done: `OwnerLost` fecha o run como `RunCanceled`/`owner_lost_after_lifecycle` — Verify: go test ./internal/pipeline -run TestApplyLifecycle_OwnerLostReportsOwnerLost -count=1

## 2. Validação e promoção

- [ ] 2.1 Correr os gates locais completos — Files: n/a — Done: build, vet, testes short/race do pipeline e OpenSpec passam — Verify: go build ./...; go vet ./...; go test ./... -short; go test -race ./internal/pipeline -short; openspec validate lifecycle-notice-audit --strict — Reqs: n/a
- [ ] 2.2 Deploy no NAS e verificar um run real com decisão de lifecycle no runlog — Files: n/a — Done: serviço activo e `aurelia debug run`/runlog mostra o evento de lifecycle do run — Verify: make deploy + systemctl + runlog do último run — Reqs: n/a
- [ ] 2.3 Promover com PR e merge após aprovação do bump/changelog — Files: n/a — Done: PR aberto e merged em `main`; tag criada e pushed — Verify: gh pr view + git tag — Reqs: n/a