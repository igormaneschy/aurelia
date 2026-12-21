# Tasks

## 1. Gate de distribuição no CI (macOS só em distribuição)

- [x] 1.1 Restringir o job `desktop-rune` a eventos de distribuição — Files: `.github/workflows/ci.yml` (edit) — Done: o job só executa com seleção de impacto + evento de distribuição (release, workflow_dispatch, push `refs/tags/v*`); pull requests e pushes de branch pulam sem alocar macOS — Verify: `go test ./internal/ciworkflow/... -count=1` — Reqs: ci-quality-gates / Go, bridge, Rune and IPC gates remain
- [x] 1.2 Endurecer a regressão por evento com a condição completa normalizada — Files: `internal/ciworkflow/rune_nonblocking_test.go`, `internal/ciworkflow/workflow_test.go` (edit) — Done: igualdade exata da condição normalizada rejeita cláusula OR/AND adicional (mutação `|| github.event_name == 'pull_request'` faz o teste falhar; restauração passa) — Verify: `go test ./internal/ciworkflow/... -count=1` — Reqs: idem 1.1
- [x] 1.3 Alinhar as referências conflitantes do contrato — Files: `desktop-rune/README.md`, `docs/OPERATIONS.md`, `.specs/codebase/TESTING.md` (edit) — Done: as descrições do `desktop-rune` restringem macOS a eventos de distribuição — Verify: `make validate-full` — Reqs: proposal What Changes

## 2. Registro OpenSpec do contrato

- [x] 2.1 Delta mínimo da capability `ci-quality-gates` — Files: `openspec/changes/desktop-rune-distribution-gate/specs/ci-quality-gates/spec.md` (create) — Done: requisito MODIFIED integral com o cenário "Rune and IPC gate" exigindo seleção + evento de distribuição — Verify: `openspec validate desktop-rune-distribution-gate --strict` — Reqs: proposal
