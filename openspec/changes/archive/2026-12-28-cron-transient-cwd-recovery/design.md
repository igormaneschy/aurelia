## Context

`internal/cron/runtime.go` resolve o `cwd` efetivo no dispatch (job, agente ou `cwd` derivado de prompt legado). Antes desta change, quando `validateCronCwd` falhava o runtime zerava o `cwd` e seguia com permissões reduzidas. `approvalRequestFingerprint` (`internal/cron/approval_request.go`) inclui `Cwd` no `policy_hash`, então a requisição sem `cwd` deixava de bater com o grant e `discardMismatchedApproval` apagava o grant. `scheduler.go` removia a execução provisória em `ErrApprovalRequired`. A caracterização na base `acb679d` (diretório de cwd aprovado removido) confirma o mecanismo: o grant é apagado, nenhuma requisição chega ao bridge e a ocorrência não é consumida.

`approval_review.go` também chama `prepareJobRequest` para montar a revisão: com cwd inválido a revisão agora falha fechada, em vez de gerar uma requisição sem cwd.

## Decisions

1. **Classificação** (`internal/cron/cwd_dispatch.go`). `classifyApprovedCwdError` devolve `ErrCwdUnavailable` só para erros de sistema com errno em {`EIO`, `ETIMEDOUT`, `ESTALE`, `EHOSTDOWN`, `ENOTCONN`}, verificados com `errors.Is`. Todo o resto é definitivo: caminho inexistente (`ENOENT`), não-diretório (`ENOTDIR`), arquivo comum, caminho longo rejeitado por `validateCronCwd`, permissão negada e erros sem classe. Não há allowlist nova; `validateCronCwd` não muda.
2. **Escopo.** Todo `cwd` efetivo não vazio passa pela classificação, seja do job, do agente ou derivado de prompt. Jobs sem `cwd` efetivo não são afetados.
3. **Transitório.** `ErrCwdUnavailable` é devolvido antes de montar a requisição. Grant, claim e ocorrência não são tocados. O log registra só o rótulo do errno (sem caminho nem erro bruto).
4. **Definitivo.** O grant é revogado por `revokeApprovedCwdGrant`, um `DELETE` condicionado a `review_revision` igual à lida pelo dispatch. Cada insert, update ou delete de grant incrementa a revisão (triggers), então uma aprovação posterior, mesmo com o mesmo conteúdo, nunca é apagada por um dispatch obsoleto. Depois devolve `ErrApprovalRequired`. Este desenho substitui o `revokeApproval` literal, que apagaria sem checar revisão.
5. **Revalidação.** A cada tentativa: `validateCronCwd` com o cwd real, `approvalRequestFingerprint` com esse cwd, `claimApprovedDispatch` com `definition_hash` e `policy_hash`. Mudança de `policy_hash` continua por `discardMismatchedApproval`, sem alteração.
6. **Uma tentativa por chamada.** Sem espera nem repetição interna; o scheduler tenta no próximo tick. Recorrente mantém a próxima ocorrência; único permanece pendente.
7. **Sem duplicação.** A claim e o registro de execução existentes são reutilizados; a recuperação gera uma única execução.

8. **Fila justa (M1).** `dueCursor` guarda `(next_run_at, id)` do último job examinado. Cada tick lê até 50 vencidos após o cursor (`ListDueJobsAfter`, keyset com parâmetros). Página cheia mantém o cursor; página curta ou vazia zera o cursor e a mesma tick recomeça do início quando a fila acabou exatamente na borda. Sem `OFFSET`. O cursor fica em memória do scheduler, protegido por `dueMu`; após reinício a fila é lida do início. Isso não toca `next_run_at`, grant nem claim.
9. **Classificação ampliada (M2).** `transientCwdErrnos` ganha `EMFILE`, `ENFILE`, `EINTR`, `EAGAIN`, `ENOMEM`, todos via `errors.Is`, inclusive quando embrulhados. Os rótulos continuam sanitizados.

## Alternatives considered

- Manter o fallback read_only: rejeitado; viola `cron-runtime-resilience`.
- Preservar o grant também em falha definitiva: rejeitado; diretório removido ou inválido exige nova revisão.
- Retry com backoff dentro do dispatch: rejeitado; espera ocupada e duplica a janela do scheduler.
- Revogar com `revokeApproval` literal: rejeitado; apagaria uma aprovação concorrente mais nova.

## Testes (nomes reais em `internal/cron`)

- `cwd_transient_test.go`: `TestApprovedCwdErrorClassification` (errnos listados, rótulos sem caminho); `TestRealCwdFailuresAreDefinitive` (ENOENT, ENOTDIR e arquivo comum reais); `TestTransientApprovedCwdKeepsGrantAndDispatchesNothing`; `TestTransientAgentCwdKeepsGrant`; `TestDefinitiveApprovedCwdFailureRevokesGrant`; `TestDefinitiveCwdRevocationKeepsNewerConcurrentGrant`; `TestJobWithoutCwdIsNotDeferredByCwdChecks`; `TestPolicyChangeRevokesGrantWithHealthyCwd` (política sintética); `TestSchedulerDefersRecurringOccurrenceOnTransientCwdAndRunsOnceAfterRecovery`; `TestSchedulerKeepsTransientOneOffPending`.
- `runtime_test.go`: `TestBridgeCronRuntime_InvalidLongCwdFailsClosed` (substitui o teste de fallback read_only).
- Transitório é sintético (`syscall.EIO` injetado via `checkCwd`), porque não há como produzir um mount transitório real neste ambiente. Os caminhos definitivos usam erros reais.

## Risks

- Errno fora da lista vira definitivo: falha segura, com mais revisões manuais.
- Um dispatch de revisão (`approval_review.go`) com cwd quebrado não gera mais revisão; o operador vê a falha e corrige o cwd.
- Sem `run_log` no adiamento: o deferimento apaga a execução provisória e só registra log sanitizado. Fica como lacuna explícita.

## Validação

`go test ./internal/cron/... -short`, `go test -race ./internal/cron/... -short`, `go vet ./internal/cron/...`, `go build ./...`, `openspec validate --all --strict --json`, `git diff --check` e `make validate` (Node 26.14.0 isolado no PATH da execução).
## Revisão pós-review e fila justa

Limitações e comportamento. Nenhuma delas amplia o contrato de `cron-execution-authorization` nem `cron-runtime-resilience`.

- **M1 — resolvido por cursor, com custo.** Antes, `ListDueJobs` lia sempre a cabeça da fila (`ORDER BY next_run_at ASC, id ASC LIMIT 50`). Adiados mantêm o `next_run_at` antigo e ocupavam a página, então um job saudável atrás de 50 ou mais adiados nunca era examinado. Agora: 50 por tick, cursor por keyset, progresso em `ceil(N/50)+1` ticks. Custo: um job que passa a vencer com `next_run_at` anterior ao cursor espera o próximo ciclo (no máximo um ciclo completo da fila). Medido em SQLite real com 50, 120 adiados e um saudável; não medido com carga de produção.
- **M2 — dez errnos transitórios.** `EIO`, `ETIMEDOUT`, `ESTALE`, `EHOSTDOWN`, `ENOTCONN`, `EMFILE`, `ENFILE`, `EINTR`, `EAGAIN` e `ENOMEM` adiam. Qualquer outro erro revoga o grant, inclusive `ENOENT`, `EACCES`, `EPERM`, `EROFS` e erros desconhecidos. Isso é fail closed: revogar exige nova revisão humana, nunca execução.
- **M3 — não aceito; risco concreto.** `os.Stat` é bloqueante e sem timeout (o `ctx` não o interrompe). Ele roda em `prepareJobRequest`, portanto também em `Begin` e `Confirm` da revisão humana: um mount travado pode segurar um tick do scheduler e a chamada de revisão. Esta change não altera o comportamento nem adiciona timeout. Gatilho para tratar: qualquer tick ou revisão observada presa em `stat`, ou latência de stat acima de alguns segundos em operação.
- **M4 — não aceito.** O adiamento grava só o rótulo do errno no log do processo. Não avisa o dono e não grava `run_log`, porque o adiamento apaga a execução provisória.

### Comportamento legado substituído

Antes, um cwd efetivo que falhava era zerado e o job seguia em `observe`/`read_only`, o que consumia a ocorrência e apagava o grant por mismatch de `policy_hash`. Caracterizado na base `acb679d` com cwd removido, pelo scheduler, para recorrente e único: grant apagado, nenhum bridge, `active` e `next_run_at` preservados, `last_run_at` nulo, nenhuma execução. Nada disso é mais permitido para cwd efetivo não vazio.

### Justificativa de complexidade

- `due_cursor.go` tem um tipo, uma interface de uma função e duas funções curtas. A paginação só existe porque adiados mantêm a cabeça da fila; sem ela, M1 não tem solução limitada.
- `store_due.go` concentra a consulta e preserva `ListDueJobs` como `listDuePage` sem cursor, para que o contrato não mude.
- `cwd_dispatch.go` continua com a tabela de errnos, agora com dez entradas, para que a lista seja revisável em um lugar.
- **`runtime.go` 554 → 573 linhas (+19 líquidas; +36/−17 no diff).** Motivo concreto, por dono:
  - `prepareJobRequest`: bloco de cwd que valida o cwd efetivo antes de montar a requisição. Esse é o dono da decisão porque a requisição é o que a revisão humana aprova, e o cwd faz parte dela.
  - `runJob` (+7 linhas, CCN 12 → 14): dois ramos `if` novos, um para adiamento transitório (log sanitizado e retorno de `ErrCwdUnavailable`) e um para revogação definitiva (`revokeAfterCwdFailure`).
  - `revokeAfterCwdFailure` (10 linhas, CCN 3): função nova, única responsabilidade é delegar a revogação condicional ao store e devolver `ErrApprovalRequired`.
  - Campos `approvals` e `checkCwd` em `BridgeCronRuntime`, atribuição em `SetApprovalStore` e default em `NewBridgeCronRuntime`: injeção para testes e acesso ao store de aprovações, sem globais.
- **Por que não extrair mais agora.** A resolução de cwd poderia sair de `prepareJobRequest` para `cwd_dispatch.go`. Mas `prepareJobRequest` também é chamado por `approval_review.go` (`Begin` e `Confirm`), e a sequência de validação é compartilhada com a revisão. Separar isso exige revisar esses chamadores e a sequência; é uma decisão de responsabilidade, adiada para uma change própria com a revisão dos chamadores.
- **Gatilho para revisitar a extração.** `runtime.go` passar de 600 linhas; `runJob` ou `prepareJobRequest` passarem de CCN 15 (limite de revisão); uma nova fonte de cwd; ou um novo errno transitório que exija lógica além da tabela.
- **`prepareJobRequest`: CCN acima do limite de revisão (15), dívida preexistente.** Valor exato não reproduzido nesta rodada: a ferramenta de medição não listou a função no relatório filtrado, então nenhum número específico é afirmado aqui. A A1 adiciona um ramo (cwd efetivo inválido).

### Testes

- `cwd_unavailable_test.go`: indisponibilidade por rename reversível com `validateCronCwd` real (único e recorrente preservam `next_run_at`, `active` e pendência); retry após falha transitória com cwd, política e definição alterados (zero bridge, zero claim); retry sem mudança executa uma vez; `Begin` e `Confirm` falham fechados.
- `cwd_fairness_test.go`: saudável atrás de 50 adiados (tick 2) e de 120 adiados (tick 3); wrap da fila sem repetir adiado no mesmo tick; recuperação sem duplicar; ticks concorrentes sob `-race`.
- `store_due_test.go`: paginação por keyset com empates em `next_run_at`, sem repetição nem lacuna.
- `cwd_transient_test.go`: classificação com EMFILE, ENFILE, EINTR, EAGAIN, ENOMEM (diretos e embrulhados); controles ENOENT, EACCES, EPERM, EROFS e desconhecido como definitivos.
- `TestStaleDispatchAfterNewerApprovalKeepsGrantSequential` (renomeado de `TestDefinitiveCwdRevocationKeepsNewerConcurrentGrant`): intercalação sequencial, sem goroutines.
- Transitório real segue impossível de produzir neste ambiente: os errnos são injetados por `checkCwd`.
