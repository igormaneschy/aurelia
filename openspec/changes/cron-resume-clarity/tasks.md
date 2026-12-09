## 1. Runtime e menu

- [x] 1.1 Recalcular `next_run_at` ao retomar job recorrente sem próximo run — Files: `internal/cron/store_jobs.go` (edit) — Done: retomar recorrente calcula um run futuro e ativa — Verify: `go test ./internal/cron -run TestResumeJobRecalculatesNextRunForRecurringJob` — Reqs: specs/cron-runtime-resilience/spec.md Requirement: Resuming a job restores a runnable schedule
- [x] 1.2 Rejeitar retomar de job `once` concluído — Files: `internal/cron/store_jobs.go` (edit) — Done: retomar `once` sem próximo run retorna erro e mantém inativo — Verify: `go test ./internal/cron -run TestResumeCompletedOnceJobFails` — Reqs: specs/cron-runtime-resilience/spec.md Requirement: Resuming a job restores a runnable schedule
- [x] 1.3 Distinguir `once` encerrado de pausado no detalhe e na lista; esconder retomar e explicar recriação — Files: `internal/telegram/cron_menu.go` (edit) — Done: status `⏹️ encerrado`, sem Pausar/Retomar, com hint de `/cron once` — Verify: `go test ./internal/telegram -run 'TestCronMenuConcludedOnceIsNotPaused|TestCronMenuPausedRecurringWithoutNextRunOffersResume'` — Reqs: specs/cron-telegram-management/spec.md Requirement: Job detail exposes state and actions
- [x] 1.4 Atualizar a legenda do menu com `⏹️ encerrado` — Files: `internal/telegram/cron_menu.go` (edit) — Done: legenda inclui encerrado — Verify: inspeção visual/teste do menu — Reqs: specs/cron-telegram-management/spec.md Requirement: Job detail exposes state and actions

## 2. Validação e deploy

- [x] 2.1 Rodar build, vet e testes relevantes — Files: n/a — Done: `go build`, `go vet`, `go test ./internal/cron ./internal/telegram` passam — Verify: os comandos — Reqs: AGENTS.md Development Commands
- [ ] 2.2 Deploy no NAS e teste live do retomar — Files: n/a — Done: `make deploy`; um job recorrente pausado/sem próximo run retoma e agenda; um `once` concluído mostra "encerrado" sem retomar — Verify: interação manual + `cron_jobs.next_run_at` — Reqs: AGENTS.md Step 6