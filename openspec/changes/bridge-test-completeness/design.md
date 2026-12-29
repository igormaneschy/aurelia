## Context

`bridge/package.json` define o script `test` como `tsx --test --test-force-exit` seguido de 32 nomes de arquivo explícitos. Não há descoberta por glob. As contagens divergem: CI #140 com 874 testes em 108 arquivos; execução local e CI #139 com 876 em 109. Um `*.test.ts` existe dentro de `bridge/node_modules/@stablelib/base64/` e aparece na busca local. Ainda não é provado que essa é a causa, nem que o runner de CI o executaria. Ver [AUD-03](../../../.specs/project/REVIEW_2026_12_v0.72.1.md). Convenção registrada no ai-memory (página global `profile/testing/use-npm-test-everywhere-and-register-new-test-files-in-bridg.md`): novo arquivo de teste do bridge é registrado em `bridge/package.json`.

## Goals / Non-Goals

**Goals:**
- Falhar automaticamente, com o nome do arquivo, quando um teste de primeiro nível não estiver no script `test`.
- Provar a guarda com um teste negativo sobre fixture sintética.
- Registrar a causa da divergência de contagem antes de qualquer alteração de lista.

**Non-Goals:**
- Não alterar nenhuma contagem esperada, nem fixar contagem global.
- Não trocar a lista manual por glob no script (muda o runner).
- Não mexer em `.github/workflows/` nem no bridge bundle.
- Production code is limited to the `Bridge.Ping` busy-slot wait (agreed by Igor on 2026-12-29, see the Fix section). Nothing else in production changes.

## Decisions

1. **Investigação primeiro.** Antes de editar `bridge/package.json`, registrar em `design.md` (seção de achados, via tarefa 1) a causa comprovada: as duas últimas entradas HARD de cada saída e a origem do arquivo extra. Se a causa não for comprovada, a guarda entra do mesmo jeito, porque ela não depende da causa.
2. **Descoberta de primeiro nível.** `readdir` de `bridge/` com `withFileTypes`, mantendo arquivos regulares cujo nome termina em `.test.ts`. Sem recursão, o que exclui `node_modules` e subdiretórios por construção.
3. **Comparação por conjunto.** `descobertos − listados` deve ser vazio. A comparação nunca usa número. Os nomes listados são extraídos do campo `test` de `package.json` por tokenização de espaços.
4. **Dono.** `bridge/test-discovery.test.ts` (novo) contém a função pura de comparação, recebe lista descoberta e lista do script como parâmetros, e os dois testes. Sem módulo de produção. Sem extração.
5. **Ordem de teste.** O teste negativo com fixture sintética é escrito e visto falhar antes da implementação completa da guarda.
6. **Registro.** `test-discovery.test.ts` entra no próprio script `test`, para que a guarda também seja verificada.

**Alternatives considered:**
- Trocar a lista por glob no script (`tsx --test *.test.ts`): rejeitado. Muda o runner e o conjunto executado sem causa comprovada.
- Fixar a contagem esperada (874, 876 ou 32): rejeitado. Quebra a cada teste novo e esconde omissões de mesmo tamanho.

## Risks / Trade-offs

- **Guarda fora da lista**: se não for registrada, nada a detecta. Mitigação: a tarefa 3.2 registra e a tarefa 4.1 confirma o conjunto.
- **Causa não encontrada**: a divergência pode ficar sem explicação. Mitigação: a tarefa 1.3 registra o que foi descartado; a guarda continua valendo.
- **Conflito com A3 em `bridge/package.json`**: merge conflict na mesma linha. Mitigação: a guarda acusa a omissão em qualquer ordem; a coordenação é de merge, não de dependência lógica.
- **Teste de CI**: se o runner de CI precisar de ajuste, parar e pedir aprovação extra (fora deste change).

## Validation

`cd bridge && npm run typecheck && npm test`, a comparação de conjuntos da tarefa 4.1, e `self-review` sobre o diff final com métricas antes/depois.

## Open Questions

Nenhuma bloqueante. O resultado da investigação registra a causa da divergência, mas não muda o requisito nem a guarda.

## Findings (2026-12-29)

### Test count divergence (tasks 1.1 to 1.3)

- Not proven. The logs of CI runs #139 and #140 are not listed: `gh run list --limit 400` across all workflows returns runs 1 to 365 and neither number. Task 1.1 (HARD entry table) is blocked until those logs are available.
- Ruled out on this tree: the registered list is not missing a top-level file. Top-level `bridge/*.test.ts` and the `test` script entries both count 33 (the guard test checks this set equality on every run).
- Ruled out: the `node_modules` test file as a runner input. `npm test` runs only the explicit names in the `test` script, so a file under `node_modules` is not executed.
- Local baseline before the guard: `npm test` reports 899 pass, 0 fail, 0 skipped. After the guard: 903 pass.
- CI selection (not a silent skip): the `bridge-typecheck` job, which runs `npm test`, is selected by path. `.github/scripts/ci_scope.py:120-129` adds it when `bridge/` changes, and `ci-required` (`.github/workflows/ci.yml:396`) aggregates the selected jobs. Run 52487719090 (bridge change) shows `bridge-typecheck` 803 pass, 0 fail. The term "Gate S" does not appear in the repository, so this section names the selector as it exists in code.

### Flaky test 2a (TestLivenessTimeout_EventsResetEscalation)

- Cause: fixed 25 ms sleeps against 20 ms watchdog stages (test-side). Fixed by bounded waits on observed warnings and a separate 500 ms urgent lead. Evidence: tasks 2a.

### Flaky test 2b (TestSchedulerRecordsCanceledExecution): verdict B, production path, no fix

- Reproduced with `-race` in a scratch copy with traces (not committed): 31/60 failing at 5 s under 4x burners in the clean run (earlier runs: 16/60 and 33/60). With a 60 s bound, 7 of 8 runs failed and none of the 7 reached the state.
- Interleaving: the test's `waitForCronBridgeState` pings every 10 ms through `ExecuteSync`. `ping` takes the single probe stream (`internal/bridge/bridge.go:448`), limited to one in flight (`internal/bridge/event_buffer.go`, `acquireKind`, probe case `probeActive >= 1`). The cron liveness ping `runJob` (`internal/cron/runtime.go:257-263`, wired at `runtime.go:78` to `Bridge.Ping`) hits the same slot.
- `Bridge.Ping` (`internal/bridge/bridge.go:632-660`) retries `errTooManyStreams` three times, 10 ms apart. When the probe slot is held across that window, `Ping` returns `bridge: ping failed: bridge: too many active request streams`, `runJob` returns before `prepare`, and no `query` is sent.
- Timings (scratch trace, 5 s bound, 60 runs): passing runs (29) reach `prepare` at median 693 ms and the state at median 747 ms; failing runs (31) fail the liveness ping at median 351 ms and never reach `prepare`.
- User-visible effect for real cron jobs: a due job whose liveness ping collides with another probe is not run. The scheduler records the execution as failed with the ping error (`internal/cron/scheduler.go:196-204`). Whether a failed occurrence is retried is not verified here. The scratch copy never exercised a real daemon.
- Trigger in the test: the 10 ms ping loop keeps the probe slot busy. The fix belongs in production (retry budget or busy handling in `Ping`/`runJob`), so this change does not patch it, per the brief.
- Not yet verified: how often other production callers probe the bridge concurrently (the only in-tree `ExecuteSync` ping caller found is `Bridge.Ping`).
- Scratch instrumentation: the node-side trace did not record (path placeholder problem in the scratch harness), so the bridge-side timestamps are absent. The Go-side timeline is complete for the failing run.


## Fix: busy probe slot (agreed by Igor on 2026-12-29)

This section supersedes the 2b verdict above (`B`, no fix). Owner: `cron-runtime-resilience` (delta in `specs/cron-runtime-resilience/spec.md`), because the observable failure is a due cron occurrence that is not run.

**Change (`internal/bridge/bridge.go`, `Ping`):** while the ping gets `errTooManyStreams`, it retries every `pingBusyRetryInterval` (10 ms) until ctx ends. Other errors return at once. When ctx ends while the slot is busy, the error wraps `ctx.Err()` and `errTooManyStreams`. A ctx without a deadline is bounded by `pingDefaultBusyWait` (30 s), which equals the longest caller deadline in the daemon (cron liveness, `cronLivenessTimeout`). The timer is reused with `Reset`. The probe slot budget, the event buffer, the scheduler and the cron error handling are unchanged.

**Probe deadlines:** the pipeline liveness probe (`internal/pipeline/liveness_timeout.go:195`) uses `livenessProbeTimeout` (5 s); TUI status 2 s and 3 s; Telegram `/status` 3 s; cron liveness 30 s. Each caller sets a deadline, so every wait is bounded by its caller.

**Wedged bridge:** a ping held by a stuck probe slot returns when its context ends, with an error that names the busy slot. The liveness probe therefore returns at its 5 s deadline with an error, and the watchdog treats that as a failed probe (existing behaviour, `TestLivenessTimeout_DeadBridgeCancelsAtFirstExpiry`). Proof at bridge level: `TestPingReturnsAtDeadlineWhileProbeSlotStaysBusy`.

**Locks:** `Ping` holds no lock between attempts. The scheduler's `mu` guards only counters (`scheduler.go:97-102`) and is not held during the run. No caller pings while holding a lock.

**User-visible effects (not measured in a running daemon):** `/status` and the TUI status now wait up to their deadline (2 s or 3 s) when the slot is busy, instead of failing in about 20 ms. The quick failure had reported "offline" falsely. A due cron job waiting on a busy slot holds its scheduler semaphore slot for up to 30 s.

**Tests (red first):** `internal/bridge/ping_busy_test.go` (red: 2 of 3 original tests failed with `too many active request streams` at about 20 ms; the cancelled-context test passed before the fix, because a cancelled context returns `context.Canceled` before the first attempt, so it guards the prompt-return path rather than proving red). `internal/cron/scheduler_busy_probe_test.go` (red on the pre-fix `bridge.go`: `bridge did not report a request with state "active:"`). The cron test's fake (`internal/bridge/testdata/probe_hold.cjs`) holds the first ping and answers a `get-state` command; a `release` command was tried first and rejected by the bridge allowlist, which is a harness bug, not a product finding.

**Reproduction of TestSchedulerRecordsCanceledExecution (`-race`, 60 runs, same command before and after):**

| Load | Before (HEAD `bridge.go`) | After |
|---|---|---|
| 4 burners | 6/60 | 0/60 |
| 32 burners (4× cores) | 21/60 | 0/60 |
| no burners | not measured | 0/100 |

The ping loop in the test does not starve the job: the retry gets the slot in the gaps between the test's round trips, so the test was not changed.

**Follow-up (not in this change):** a `once` job is deactivated on any finished failed execution, including a transient pre-start failure (`internal/cron/scheduler.go:207-209`, `job.Active = false`, `job.NextRunAt = nil`). The fix removes the busy-slot cause; the deactivation policy is open.
