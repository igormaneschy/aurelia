## 0. Baseline e medição

- [x] 0.1 Criar teste de sobreposição com dois jobs bloqueados até ambos arrancarem — Files: internal/cron/scheduler_concurrency_test.go (create) — Done: o segundo job começa antes de o primeiro terminar — Verify: go test ./internal/cron -run TestSchedulerRunsTwoJobsConcurrently -count=1 — Reqs: specs/cron-runtime-resilience/spec.md Scenario: Two jobs overlap
- [x] 0.2 Criar teste de limite com três jobs e máximo de dois ativos — Files: internal/cron/scheduler_concurrency_test.go (edit) — Done: o terceiro só começa depois de um slot libertar — Verify: go test ./internal/cron -run TestSchedulerBoundsConcurrencyToTwo -count=1 — Reqs: specs/cron-runtime-resilience/spec.md Scenario: Third job waits for a slot

## 1. Implementação

- [x] 1.1 Adicionar `Concurrency` a `SchedulerConfig` com default 2 em `NewScheduler` — Files: internal/cron/types.go (edit), internal/cron/scheduler.go (edit) — Done: o default é 2 e os testes podem fixar 1 para ordem determinística — Verify: go build ./... — Reqs: design.md Decision 1
- [x] 1.2 Alterar `RunDueJobs` para adquirir slots, lançar goroutines, recolher resultados e aguardar o WaitGroup — Files: internal/cron/scheduler.go (edit) — Done: erros e `processed` são atualizados com mutex e o lote devolve o agregado no fim — Verify: go test ./internal/cron -run 'TestSchedulerRunsTwoJobsConcurrently|TestSchedulerBoundsConcurrencyToTwo|TestRunDueJobsContinuesAfterPersistenceFailure' -count=1 — Reqs: design.md Decision 2
- [x] 1.3 Ajustar os testes que dependem da ordem serial para usar `Concurrency: 1` — Files: internal/cron/scheduler_batch_test.go (edit), internal/cron/scheduler_test.go (edit) — Done: os testes existentes continuam determinísticos e o teste de concorrência usa o default 2 — Verify: go test ./internal/cron -short -count=1 — Reqs: design.md Decision 2

## 2. Documentação, validação e promoção

- [x] 2.1 Documentar o limite de concorrência e o efeito no head-of-line em `docs/OPERATIONS.md`/`docs/CRON_APPROVAL.md` — Files: docs/OPERATIONS.md (edit), docs/CRON_APPROVAL.md (edit) — Done: o runbook descreve dois jobs em paralelo e o terceiro à espera — Verify: revisão manual — Reqs: n/a
- [x] 2.2 Correr os gates locais completos — Files: n/a — Done: build, vet, testes short, race de cron e OpenSpec passam — Verify: go build ./...; go vet ./...; go test ./... -short; go test -race ./internal/cron -short; openspec validate cron-bounded-concurrency --strict — Reqs: n/a
- [x] 2.3 Deploy no NAS e validar dois jobs aprovados em paralelo — Files: n/a — Done: dois jobs arrancam antes de um terminar e o terceiro espera — Verify: make deploy + journal/DB + teste no Telegram — Reqs: n/a — Resultado 2026-12-09: v0.57.6 deployed; a sobreposição live não se concretizou porque a segunda aprovação chegou depois de o lote já ter arrancado com o primeiro job. O comportamento está coberto por `TestSchedulerRunsTwoJobsConcurrently` e `TestSchedulerBoundsConcurrencyToTwo`.
- [x] 2.4 Promover com PR e merge após aprovação do bump/changelog — Files: n/a — Done: PR merged em `main` e tag criada — Verify: gh pr view + git tag — Reqs: n/a — Resultado 2026-12-09: PR #98 merged; tag v0.57.6 criada e pushed.
