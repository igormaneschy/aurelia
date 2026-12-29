# Proposal

## Why

O relatório v0.72.1 ([AUD-03](../../../../.specs/project/REVIEW_2026_12_v0.72.1.md)) registra que `bridge/package.json` lista os testes do bridge à mão. A lista atual tem 32 arquivos e coincide com os 32 `*.test.ts` de primeiro nível fora de `node_modules` (verificado por leitura na base `721a1da`). Mesmo assim, o CI #140 rodou 874 testes em 108 arquivos, enquanto a execução local e o CI #139 rodaram 876 em 109. A causa não está comprovada. Hoje um teste novo fora da lista passa sem falhar, e A3 (`audit-summary-integrity`) vai criar `bridge/audit-summary-contract.test.ts`, que precisa ser detectado.

## What Changes

- Investigar a divergência 874/108 × 876/109 sem alterar a contagem: identificar as duas últimas entradas marcadas HARD em cada saída e registrar a causa só quando comprovada.
- Adicionar uma guarda automática que compara os `*.test.ts` de primeiro nível de `bridge/` com os nomes do script `test` de `bridge/package.json` e falha com o nome de cada arquivo omitido.
- Adicionar um teste negativo com fixture sintética que prova que a guarda detecta suíte incompleta.
- Não fixar contagem global de testes ou de arquivos.
- Mudanças em CI (`.github/workflows/`) não fazem parte deste change; se algum passo as exigir, parar e pedir aprovação extra.

## Capabilities

### New Capabilities

- `bridge-test-discovery`: descoberta e registro dos arquivos de teste do pacote bridge no script `test` npm.

### Modified Capabilities

Nenhuma. O runner `tsx --test` e o contrato de testes existentes não mudam.

## Impact

- `bridge/package.json` (script `test`): registro do novo arquivo de guarda.
- `bridge/test-discovery.test.ts` (novo): guarda e teste negativo.
- Nenhum código de produção, nenhuma mudança de CI, NAS, bridge bundle ou memória.
- Coordenação: A3 também registra um teste em `bridge/package.json`; a guarda acusa a omissão em qualquer ordem de merge.

## Addendum: flaky Go tests (agreed by Igor on 2026-12-29)

- Fix `TestLivenessTimeout_EventsResetEscalation` (`internal/pipeline/liveness_timeout_test.go`): replace fixed 25 ms sleeps with bounded waits on observed warnings, and separate the urgent lead from the idle stage. Measured before: 1/200 failures with `-race` quiet, 2/200 under load; after: 0/200 and 0/200 on the same command.
- Investigate `TestSchedulerRecordsCanceledExecution` (`internal/cron`): reproduced with `-race` (1/60 quiet, 16/60 under load). Cause not proven in this change; if it is a production defect it must be reported, not patched by timeout increase.


## Addendum 2: busy probe slot fix (agreed by Igor on 2026-12-29)

- Production defect behind `TestSchedulerRecordsCanceledExecution`: `Bridge.Ping` gave up after about 20 ms when the single probe slot was held by another health check, so a due cron job whose liveness check met the slot was failed and not run. Owner: `cron-runtime-resilience`. Planned for the next release; no version bump in this change.
- Scope: the wait covers a slot held by another health check, up to the caller's deadline. At the deadline the job still fails, and a `once` job is still deactivated (follow-up 6.6, open). The 30 s bound applies only to a caller without a deadline.
- Production change limited to `Bridge.Ping`. No change to the slot budget, the event buffer, the scheduler or cron error handling.
