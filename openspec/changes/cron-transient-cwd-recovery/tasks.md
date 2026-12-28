## 1. Caracterização antes de mudar código

- [x] 1.1 Reproduzir a perda de grant quando o cwd aprovado falha após aprovação (via `discardMismatchedApproval`, `approval_store.go:128-135`). Reproduzido por caracterização na base `acb679d` (árvore temporária fora do repositório): cwd aprovado removido apaga o grant e não chega ao bridge. Limite: errno transitório não é reproduzível em disco real; o teste comprometido em `internal/cron` cobre o código novo, não o antigo.
- [x] 1.2 Registrar o comportamento atual de recorrente e único sob falha de cwd. Caracterização na base, via scheduler, com cwd removido: recorrente e único mantêm `active` e `next_run_at`, `last_run_at` nulo, nenhuma execução, grant apagado. Mesmo limite de 1.1 para o errno transitório.

## 2. Classificação de cwd

- [x] 2.1 Criar `internal/cron/cwd_dispatch.go` com `resolved|transient|definitive` e o erro `ErrCwdUnavailable`. Implementado como `classifyApprovedCwdError` com dois erros sentinela (transitório e definitivo).
- [x] 2.2 Testes de tabela: errnos transitórios listados (sintéticos, injetados); `ENOENT`, `ENOTDIR` e arquivo comum reais como definitivos; erro sem classe como definitivo. Não há allowlist no código (o texto anterior sobre allowlist foi removido). Permissão negada (`EACCES`) é coberta só por tabela sintética.

## 3. Dispatch fail closed

- [x] 3.1 Editar `internal/cron/runtime.go` (bloco de cwd) para nunca montar requisição com cwd vazio para um cwd efetivo não vazio que falha. Aplica-se a job, agente e prompt legado.
- [x] 3.2 Transitório: retornar `ErrCwdUnavailable` sem chamar o bridge. Definitivo: revogação condicionada à revisão lida (não o `revokeApproval` literal) e retorno de `ErrApprovalRequired`, sem execução.

## 4. Revogação e claim

- [x] 4.1 Teste: mudança de `policy_hash` após aprovação continua revogando (`TestPolicyChangeRevokesGrantWithHealthyCwd`).
- [x] 4.2 Teste: transitório mantém grant e não grava claim de despacho; definitivo revoga. Coberto por `assertTransientOutcome` (claims = 0) e `TestDefinitiveApprovedCwdFailureRevokesGrant`.
- [x] 4.3 Revalidação: antes de executar, `definition_hash`, `policy_hash` e claim são recalculados com o cwd real. Coberto por `TestTransientRetry*` (cwd renomeado, política e definição alterados entre a falha transitória e o retry: zero bridge, zero claim) e por `TestTransientRetryAfterUnchangedDefinitionRunsOnceWithOneClaim` (retry sem mudança executa uma vez, com uma claim).

## 5. Scheduler sem laço ocupado

- [x] 5.1 Editar `internal/cron/scheduler.go` (tratamento de `ErrApprovalRequired`) para tratar `ErrCwdUnavailable` sem remover a ocorrência de único.
- [x] 5.2 Teste: uma tentativa por chamada de dispatch (contador de checagens igual a 1); nova tentativa só no tick seguinte.
- [x] 5.3 Testes: recorrente mantém a próxima ocorrência; único permanece pendente.

## 6. Sem duplicação

- [x] 6.1 Teste: dois ticks após recuperação geram exatamente uma execução e uma claim.

## 7. Validação e revisão

- [x] 7.1 `go test ./internal/cron/... -short` (sem skips), `go test -race` e `go vet ./internal/cron/...` verdes.
- [x] 7.2 `go build ./...` verde.
- [x] 7.3 `self-review` sobre o diff final, com métricas antes/depois registradas (ver relatório).
- [x] 7.4 Deploy NAS e validação ao vivo conforme `AGENTS.md`, somente após aprovação de promoção. — 2026-12-28 15:41 UTC, deploy `20261228T154113Z-48d38ed8` pelo fluxo endurecido (`harden-nas-deploy`): troca atômica e restart executados; saúde `healthy` (serviço `active`, `NRestarts=0`, binário/SHA conferidos, `Aurelia v0.73.0`, marcador `bridge started — waiting for commands on stdin` no journal); contagens antes/depois `jobs=7 approvals=5` preservadas; sem rollback. O errno transitório real segue não reproduzível neste ambiente e permanece coberto por testes sintéticos do pacote; a validação live cobre deploy, saúde do daemon, startup do scheduler e preservação de jobs/grants.
## 8. Fila justa e classificação ampliada (revisão pós-A1)

- [x] 8.1 Testes de fila com SQLite real: saudável atrás de 50 e de 120 adiados, wrap sem repetição no tick, recuperação sem duplicar, ticks concorrentes sob `-race` (`cwd_fairness_test.go`).
- [x] 8.2 Teste de paginação por keyset com empates em `next_run_at` (`store_due_test.go`).
- [x] 8.3 Cursor no scheduler (`due_cursor.go`) e consulta por keyset (`store_due.go`); `ListDueJobs` mantém o contrato.
- [x] 8.4 M2: EMFILE, ENFILE, EINTR, EAGAIN e ENOMEM transitórios (diretos; EMFILE também embrulhado); ENOENT, EACCES, EPERM, EROFS e desconhecido continuam definitivos.
- [x] 8.5 Design e proposta documentam M1 (resolvido, com custo) e M2 (dez errnos); M3 e M4 registrados como não aceitos.
- [x] 8.6 `make validate` e `make validate-full` com Node 26.14.0 isolado no PATH: PASS nos dois.
