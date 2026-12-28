## Why

Um job cron com `cwd` aprovado cujo diretório fica indisponível no dispatch (ex.: mount de rede caído) hoje cai silenciosamente para `observe/read_only`. A requisição sai com `cwd=""`; `approvalRequestFingerprint` (`internal/cron/approval_request.go:31-50`) inclui `Cwd` no `policy_hash`; esse hash deixa de bater com o grant gravado; `verifyApproval` (`internal/cron/runtime.go:94-104`) chama `discardMismatchedApproval` (`internal/cron/approval_store.go:128-135`), que apaga o grant. A indisponibilidade transitória vira perda de aprovação humana, e o job exige nova revisão sem que a definição nem a política efetiva tenham mudado.

Evidência (base `721a1da`, tag `v0.72.1`):
- `internal/cron/runtime.go:375-388`: falha de `validateCronCwd` zera `cwd`, define `cwdAllowsExecution=false` e segue com permissões reduzidas.
- `internal/cron/approval_request.go:31-50`: `policy_hash` (request fingerprint) inclui `Cwd`, `Security` e `AllowedTools`.
- `internal/cron/approval_store.go:128-135`: `discardMismatchedApproval` remove grants com `definition_hash` igual e `policy_hash` diferente.
- `internal/cron/scheduler.go:168`: `ErrApprovalRequired` remove a execução provisória sem distinguir indisponibilidade transitória.

O requisito vigente `cron-runtime-resilience` ("Invalid approved cwd fails closed") já exige fail closed com o job pendente; a implementação atual o viola no caso transitório.

## What Changes

- Indisponibilidade **transitória comprovada** do `cwd` aprovado (erro de sistema de classe transitória, ver design D1) não monta requisição com `cwd=""`, não executa em `observe/read_only` nem em outro diretório, não consome a ocorrência e **preserva o grant**.
- Falha **definitiva** ou de classe desconhecida do `cwd` mantém o fail closed e **revoga** o grant pelo caminho de revogação existente; a próxima execução exige nova revisão humana.
- Revogação continua valendo para mudança de `definition_hash` **ou** de `policy_hash` efetivo. Nada nesta change enfraquece o claim de aprovação.
- Antes de cada execução, o dispatch revalida ambos os hashes e o claim com o `cwd` real recuperado; nenhum resultado de tentativa anterior é reaproveitado.
- Uma tentativa por tick do scheduler; sem laço de espera ou retry ocupado dentro do dispatch.
- Recorrente mantém o próximo disparo elegível; único (`run_at`) permanece pendente sem ser consumido.
- `run_log` registra a causa sem caminho completo em superfícies de usuário.

**BREAKING**: jobs que hoje executam com fallback read_only deixam de executar durante a indisponibilidade do diretório aprovado.

- Fila justa (M1): cada tick examina no máximo 50 jobs vencidos, em ordem `(next_run_at, id)`, com cursor em memória que avança por página. Um job saudável atrás de adiados é despachado em no máximo `ceil(N/50)+1` ticks. Adiados não são consumidos, reagendados nem repetidos no mesmo tick.
- Errnos transitórios adicionais (M2): `EMFILE`, `ENFILE`, `EINTR`, `EAGAIN`, `ENOMEM`. `ENOENT`, `EACCES`, `EPERM`, `EROFS` e erros desconhecidos continuam definitivos.
- Não aceita: M3 (`os.Stat` bloqueante, preexistente) e M4 (log sanitizado não é aviso ao dono nem `run_log`). Ambos seguem registrados como limitações.

## Capabilities

### New Capabilities

Nenhuma.

### Modified Capabilities

- `cron-runtime-resilience`: MODIFIED "Invalid approved cwd fails closed"; ADDED "Transient cwd unavailability is retried without losing the grant".
- `cron-execution-authorization`: ADDED "Approval grant is revoked on definition or policy change, except proven transient unavailability".

## Owner e extrações permitidas

- Dono: `internal/cron` (`runtime.go`, `scheduler.go`, `approval_store.go`, `approval_request.go`, `approval_review.go` para o caminho de revogação existente).
- Extração permitida: `internal/cron/cwd_dispatch.go` para classificar o erro de cwd. Não tocar `bridge/`, `internal/security/` nem `scripts/`.

- Dono adicional da fila: `internal/cron/due_cursor.go` (cursor e paginação do scheduler) e `internal/cron/store_due.go` (consulta por keyset). `ListDueJobs` mantém o contrato.

## Invariantes

- Nenhuma execução com `cwd` diferente do aprovado, nem com permissões reduzidas silenciosas.
- Grant só é preservado em indisponibilidade transitória comprovada; em todos os outros casos mudança de `definition_hash` ou `policy_hash` revoga.
- Antes de executar, `definition_hash`, `policy_hash` e claim são revalidados com o `cwd` real.
- Cada ocorrência gera no máximo uma execução.

## Non-goals

- Não alterar o formato de `approvalRequestFingerprint` nem o texto da revisão humana.
- Não adicionar notificação no Telegram nesta change.
- Não mudar `validateCronCwd` para aceitar caminhos novos.

## Impact

- Código: `internal/cron/` (runtime, scheduler, approval store, request fingerprint e testes).
- Dados: nenhuma migração; grants existentes continuam válidos.
- Operação: jobs com diretório em mount instável deixam de executar durante a indisponibilidade.