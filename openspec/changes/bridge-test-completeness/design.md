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
- Não reorganizar testes nem tocar código de produção.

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
