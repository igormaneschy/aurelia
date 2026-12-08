## 0. Repro

- [x] 0.1 Criar teste de app que verifica o cutoff de retenção: run terminal antigo removido, recente e running preservados — Files: cmd/aurelia/app_test.go (edit) — Done: `pruneRunlog` remove apenas o run terminal fora da janela — Verify: go test ./cmd/aurelia -run TestAppPruneRunlogRespectsRetention -count=1 — Reqs: specs/runtime-operations/spec.md Scenario: Running and recent runs are preserved

## 1. Implementação

- [x] 1.1 Extrair `pruneRunlog` com timeout de 30s e adicionar o worker de prune periódico (arranque + ticker 24h) ligado a `a.cronCtx` — Files: cmd/aurelia/app.go (edit) — Done: o prune corre no arranque e diariamente; retenção 0 não agenda nada — Verify: go test ./cmd/aurelia -run TestAppPruneRunlogRespectsRetention -count=1 — Reqs: design.md Decision 1
- [x] 1.2 Substituir a chamada `go a.pruneRunlogOnStartup()` pelo worker com `goSafe` — Files: cmd/aurelia/app.go (edit) — Done: o worker termina quando `a.cronCtx` é cancelado e não deixa goroutine no shutdown — Verify: go build ./... — Reqs: design.md Decision 2

## 2. Documentação, validação e promoção

- [x] 2.1 Documentar o prune periódico em `docs/OPERATIONS.md` — Files: docs/OPERATIONS.md (edit) — Done: o runbook descreve o intervalo, a retenção 0 e a preservação de runs running — Verify: revisão manual — Reqs: n/a
- [x] 2.2 Correr os gates locais completos — Files: n/a — Done: build, vet, testes short, race de cmd/runlog e OpenSpec passam — Verify: go build ./...; go vet ./...; go test ./... -short; go test -race ./cmd/aurelia ./internal/runlog -short; openspec validate runlog-periodic-prune --strict — Reqs: n/a
- [x] 2.3 Deploy no NAS e verificar que o daemon arranca e o worker não regista erros — Files: n/a — Done: `aurelia.service` ativo e journal sem falhas de prune — Verify: make deploy + journalctl — Reqs: n/a — Resultado 2026-12-08: v0.57.5 deployed e serviço ativo; sem falhas de prune no journal.
- [x] 2.4 Promover com PR e merge após aprovação do bump/changelog — Files: n/a — Done: PR merged em `main` e tag criada — Verify: gh pr view + git tag — Reqs: n/a — Resultado 2026-12-08: PR #97 merged; tag v0.57.5 criada e pushed.
