## Context

`internal/cron/runtime.go:375-388` resolve o `cwd` no dispatch e, quando `validateCronCwd` falha, zera `cwd` e segue. `approvalRequestFingerprint` (`internal/cron/approval_request.go:31-50`) calcula o `policy_hash` incluindo `Cwd`. `verifyApproval` (`runtime.go:94-104`) chama `claimApprovedDispatch` e, se não houver match, `discardMismatchedApproval` (`approval_store.go:128-135`), que remove grants com mesmo `definition_hash` e `policy_hash` diferente. Assim, a requisição com `cwd=""` apaga o grant. `scheduler.go:168` remove a execução provisória em `ErrApprovalRequired`. `approval_review.go` já expõe o caminho de revogação por dono (`r.store.revokeApproval`).

## Decisions

1. **Classificação.** `internal/cron/cwd_dispatch.go` devolve `resolved`, `transient` ou `definitive`. `transient` só para erros de sistema com errno em {`EIO`, `ETIMEDOUT`, `ESTALE`, `EHOSTDOWN`, `ENOTCONN`} verificados com `errors.Is`. Caminho inexistente, não-diretório, fora da allowlist, permissão negada e qualquer erro não listado são `definitive`. Na dúvida, fail closed com revogação.
2. **Transitório comprovado.** Retorna `ErrCwdUnavailable` antes de montar qualquer requisição. Grant e claim não são tocados; a ocorrência não é consumida.
3. **Definitivo ou desconhecido.** Não monta requisição com `cwd=""`; revoga o grant do job pelo caminho `revokeApproval` existente; o job fica pendente e exige nova revisão humana.
4. **Revogação por política.** Mudança de `policy_hash` efetivo (qualquer campo de `approvalRequestPolicy`) continua revogando via `discardMismatchedApproval`; esta change não altera essa regra.
5. **Revalidação antes de executar.** A cada tentativa: `validateCronCwd` com o cwd real, `approvalRequestFingerprint` com esse cwd, `claimApprovedDispatch` com `definition_hash` e `policy_hash`. Qualquer divergência revoga e não executa.
6. **Sem loop ocupado.** O dispatch faz uma tentativa por chamada; não há espera, sleep ou repetição interna. A próxima tentativa acontece no tick seguinte do scheduler. Recorrente mantém a próxima ocorrência elegível; único permanece pendente.
7. **Sem duplicação.** A ocorrência é reivindicada com a chave de execução já existente; falha transitória libera a reivindicação sem gerar execução.

## Alternatives considered

- Manter o fallback read_only: rejeitado; viola `cron-runtime-resilience`.
- Preservar o grant também em falha definitiva: rejeitado; um diretório removido ou inválido deve exigir nova revisão.
- Retry com backoff dentro do dispatch: rejeitado; cria espera ocupada e duplica a janela do scheduler.
- Enfraquecer o claim ignorando `policy_hash` no caso transitório: rejeitado; a revalidação integral é obrigatória.

## Testes específicos

- `TestTransientCwdKeepsGrantAndBuildsNoRequest`: errno transitório; nenhuma chamada ao bridge; grant presente.
- `TestDefinitiveCwdRevokesGrant`: caminho inexistente e erro desconhecido revogam o grant e não executam.
- `TestPolicyHashChangeStillRevokes`: mudança de `AllowedTools` ou `Security` após aprovação revoga, mesmo com cwd transitório anterior.
- `TestRecoveryRevalidatesDefinitionAndPolicyBeforeExecution`: após recuperação, ambos os hashes e o claim são recalculados antes da execução.
- `TestSingleAttemptPerTick`: o dispatch não repete a tentativa dentro da mesma chamada (contador de chamadas ao `validateCronCwd` igual a 1).
- `TestRecurringTransientKeepsNextOccurrence` e `TestOneOffTransientStaysPending`.
- `TestNoDuplicateExecutionAfterRecovery`: dois ticks após recuperação geram exatamente uma execução.

## Risks

- Errno fora da lista é tratado como definitivo: falha segura, mais revisão manual. Mitigação: tabela de casos em `cwd_dispatch_test.go`.
- Recorrentes podem atrasar um tick; registrado em `run_log`.

## Validação

`go test ./internal/cron/... -short`, `go vet ./internal/cron/...`, `go build ./...`. Esta change é só planejamento; a implementação segue o fluxo de branch do `AGENTS.md`.