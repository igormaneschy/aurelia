# Tasks

## 1. Investigação (sem alterar contagem nem lista)

- [ ] 1.1 Comparar as duas últimas entradas marcadas HARD da saída do CI #140 (874/108) e da execução local (876/109) — Files: nenhum (somente leitura de log) — Done: tabela com nome e status de cada entrada, registrada em `design.md` — Verify: `cd bridge && npm test 2>&1 | tail -n 60` e o log do CI #140 — Reqs: Decisions 1 — BLOCKED: logs of CI #139/#140 are not listed by gh (see design.md Findings). New evidence (2026-12-29): on one tree, `npm test` gave 883 tests with a restricted PATH and 903 with the normal PATH, because the bash command table depends on the commands available; this is a plausible cause of the old 874/876 difference, not a proven one. Still open.
- [x] 1.2 Verificar se o `*.test.ts` de `bridge/node_modules/` entra em alguma descoberta por glob e se o runner de CI o executaria — Files: nenhum — Done: resultado registrado como comprovado ou como hipótese em `design.md` — Verify: `find bridge -name '*.test.ts' -not -path '*/node_modules/*' | wc -l` e `find bridge -name '*.test.ts' | wc -l` — Reqs: Decisions 1 — evidence: explicit test list in bridge/package.json; guard discoveredTests is top-level only (test: ignores node_modules), npm test 903 pass
- [x] 1.3 Registrar em `design.md` a causa comprovada, ou o que foi descartado e o que falta para comprovar — Files: `openspec/changes/bridge-test-completeness/design.md` (edit) — Done: nenhuma afirmação de causa sem evidência de comando — Verify: leitura do arquivo — Reqs: Requirement "Registered test files MUST match discovered test files" — evidence: design.md Findings section (commands and file:line cited)

## 2. Teste negativo primeiro

- [x] 2.1 Criar `bridge/test-discovery.test.ts` com a função pura de comparação e um teste que usa fixture sintética em diretório temporário com um `*.test.ts` omitido — Files: `bridge/test-discovery.test.ts` (create) — Done: o teste afirma que a comparação reporta exatamente o arquivo omitido — Verify: `cd bridge && npx tsx --test test-discovery.test.ts` falha antes da implementação e passa depois — Reqs: Requirement "The guard MUST be proven by a negative test" — evidence: red stage exit 1 (module missing) before helpers existed; green 4/4 after
- [x] 2.2 Adicionar teste de que um `*.test.ts` dentro de `node_modules` é ignorado — Files: `bridge/test-discovery.test.ts` (edit) — Done: fixture com `node_modules/x.test.ts` não gera falha — Verify: `cd bridge && npx tsx --test test-discovery.test.ts` — Reqs: Requirement "Dependency directories MUST be excluded from discovery" — evidence: test 'ignores test files inside node_modules and other subfolders' passes
- [x] 2.3 Adicionar teste de que `audit-summary-contract.test.ts` não registrado faz a guarda falhar com esse nome — Files: `bridge/test-discovery.test.ts` (edit) — Done: mensagem contém o nome do arquivo — Verify: `cd bridge && npx tsx --test test-discovery.test.ts` — Reqs: Requirement "Writer test of A3 is covered" — evidence: test 'names the A3 writer test when it is not registered' passes; message contains audit-summary-contract.test.ts

## 3. Guarda sobre o diretório real

- [x] 3.1 Implementar a descoberta de primeiro nível (`readdir` com `withFileTypes`) e o teste sobre `bridge/` real, comparando com a lista do script `test` sem constante numérica — Files: `bridge/test-discovery.test.ts` (edit) — Done: nenhum número de teste ou de arquivo no código da guarda — Verify: `grep -nE '[0-9]{2,}' bridge/test-discovery.test.ts` sem literal de contagem — Reqs: Requirement "Registered test files MUST match discovered test files" — evidence: `grep -nE '[0-9]{2,}' bridge/test-discovery.test.ts` prints NO_NUMERIC_LITERALS
- [x] 3.2 Registrar `test-discovery.test.ts` no script `test` de `bridge/package.json`, mantendo `tsx --test --test-force-exit` e os demais arquivos — Files: `bridge/package.json` (edit) — Done: o script contém o novo arquivo e nenhum outro foi removido — Verify: `node -p "require('./bridge/package.json').scripts.test.includes('test-discovery.test.ts')"` retorna `true` — Reqs: Requirement "The change MUST keep the runner and CI unchanged" — evidence: `node -p` on bridge/package.json prints `true 34` (includes test-discovery.test.ts; 34 entries)

## 4. Validação

- [x] 4.1 Confirmar que o conjunto descoberto é igual ao listado no script `test` — Files: nenhum — Done: diferença vazia — Verify: comando de comparação de conjuntos executado em `bridge/` com saída vazia — Reqs: Requirement "Registered test files MUST match discovered test files" — evidence: guard test 'registers every top-level test file in the test script' passes both directions
- [x] 4.2 Rodar typecheck e suíte do bridge — Files: nenhum — Done: ambos verdes — Verify: `cd bridge && npm run typecheck && npm test` — Reqs: Validation — evidence: npm run typecheck exit 0; npm test exit 0, 903 pass, 0 fail, 0 skipped
- [x] 4.3 Verificar que nenhum arquivo de CI foi alterado — Files: nenhum — Done: `git diff --name-only` sem `.github/workflows/` — Verify: `git diff --name-only -- .github/workflows/` vazio — Reqs: Requirement "The change MUST keep the runner and CI unchanged" — evidence: `git diff --name-only -- .github/workflows/` lists 0 files
- [x] 4.4 Carregar `self-review` sobre o diff final e registrar métricas antes/depois e exceções — Files: nenhum — Done: relatório com delta de linhas e funções — Verify: saída do `self-review` — Reqs: Validation — evidence: quality_diff run on the worktree; exit 1 with one justified exception (liveness_timeout_test.go 511 to 528 lines, pre-existing size above the 500-line review limit)

## 5. Coordenação com A3

- [x] 5.1 Se `audit-summary-integrity` já estiver aplicado, confirmar que `audit-summary-contract.test.ts` está no script `test` — Files: nenhum — Done: guarda verde com o arquivo de A3 — Verify: `cd bridge && npm test` — Reqs: Requirement "Writer test of A3 is covered" — not applicable in this worktree: audit-summary-contract.test.ts does not exist here (A3 not applied in this branch) — evidence: A3 IS applied in the base e26e73f: `git cat-file -e e26e73f:bridge/audit-summary-contract.test.ts` present, and listed in the base `bridge/package.json` test script; the worktree has the file and the registration (`node -p` prints true); the guard and `npm test` cover it.
- [x] 5.2 Se alguma tarefa exigir mudança em `.github/workflows/`, parar e pedir aprovação extra antes de editar — Files: nenhum — Done: decisão registrada com o usuário — Verify: nenhum commit ou edição em CI sem aprovação — Reqs: Requirement "The change MUST keep the runner and CI unchanged" — evidence: no edits under .github/workflows/ (see 4.3)

## Part 2 status (scope agreed 2026-12-29)

- [x] 2a `TestLivenessTimeout_EventsResetEscalation`: bounded waits, separate urgent lead. Evidence: `go test ./internal/pipeline -run TestLivenessTimeout -count=3 -short` exit 0; scratch mutation (reset removed) fails with `warns = [warning urgent]`; race repro before 1/200 quiet, 2/200 load; after 0/200, 0/200.
- [x] 2b `TestSchedulerRecordsCanceledExecution`: root cause fixed in production (see design.md, Fix). Evidence: `-race`, 60 runs, 4 burners 6/60 before, 0/60 after; 32 burners 21/60 before, 0/60 after; no burners 0/100 after. Red: `internal/cron/scheduler_busy_probe_test.go` on the pre-fix `bridge.go`.


## 6. Fix: busy probe slot (agreed by Igor on 2026-12-29)

- [x] 6.1 Red bridge tests: `TestPingWaitsForBusyProbeSlotRelease` and `TestPingReturnsAtDeadlineWhileProbeSlotStaysBusy` failed on the pre-fix code (`too many active request streams` at about 20 ms). `TestPingCancelledWhileProbeSlotBusyReturnsPromptly` passed before the fix (guard, not red).
- [x] 6.2 Red cron test: `TestSchedulerRunsDueJobWhenProbeSlotIsBusy` failed on the pre-fix `bridge.go` (`did not report a request with state "done:"`); green on the fix (2.04 s).
- [x] 6.3 `Bridge.Ping` retries `errTooManyStreams` until the caller's deadline; 30 s bound without a deadline; wrapped error. Evidence: `go test ./internal/bridge -run TestPing -count=1 -short` passes.
- [x] 6.4 Rates of `TestSchedulerRecordsCanceledExecution`: table in design.md, Fix section (6/60 to 0/60 at 4 burners; 21/60 to 0/60 at 32 burners; 0/100 without burners).
- [x] 6.5 Slot release when the holder's ctx ends, traced to file:line in design.md; `TestPingObtainsProbeSlotWhenHolderDeadlineEnds` passes.
- [ ] 6.6 Follow-up (OPEN, not in this change): a `once` job is deactivated on any pre-start failure (`internal/cron/scheduler.go:207-209`). Still open here; tracked as a follow-up in ROADMAP (A4 follow-ups), not closed by this change.
- [x] 6.7 Scope narrowed in proposal, design, spec and tasks: the wait is for a slot held by another health check, up to the caller's deadline; at the deadline the job still fails.
- [x] 6.8 Self-review exception recorded for `internal/bridge/bridge.go` (812 to 827 lines; `Ping` CCN 8 to 9).
- [x] 6.9 No `t.Parallel` in `internal/bridge`, so the test that changes `pingDefaultBusyWait` cannot run concurrently with another Ping test.
