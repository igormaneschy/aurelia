## 1. Caracterização antes de mudar código

- [ ] 1.1 Reproduzir em teste do pacote `internal/cron` a perda de grant quando `validateCronCwd` falha após aprovação (via `discardMismatchedApproval`, `approval_store.go:128-135`).
- [ ] 1.2 Registrar em teste o comportamento atual de recorrente e único sob falha de cwd.

## 2. Classificação de cwd

- [ ] 2.1 Criar `internal/cron/cwd_dispatch.go` com `resolved|transient|definitive` e o erro `ErrCwdUnavailable`.
- [ ] 2.2 Testes de tabela: errno transitórios listados; caminho inexistente, não-diretório, fora da allowlist, permissão negada e erro desconhecido como `definitive`.

## 3. Dispatch fail closed

- [ ] 3.1 Editar `internal/cron/runtime.go` (bloco de cwd, linhas ~375-388) para nunca montar requisição com `cwd=""`.
- [ ] 3.2 Transitório: retornar `ErrCwdUnavailable` sem chamar o bridge; definitivo: revogar pelo caminho `revokeApproval` e não executar.

## 4. Revogação e claim

- [ ] 4.1 Teste: mudança de `policy_hash` após aprovação continua revogando.
- [ ] 4.2 Teste: transitório mantém grant e claim; definitivo revoga.
- [ ] 4.3 Revalidação: antes de executar, `definition_hash`, `policy_hash` e claim são recalculados com o cwd real.

## 5. Scheduler sem laço ocupado

- [ ] 5.1 Editar `internal/cron/scheduler.go` (tratamento de `ErrApprovalRequired`, linha ~168) para tratar `ErrCwdUnavailable` sem remover a ocorrência de único.
- [ ] 5.2 Teste: uma tentativa por chamada de dispatch; nova tentativa só no tick seguinte.
- [ ] 5.3 Testes: recorrente mantém a próxima ocorrência; único permanece pendente.

## 6. Sem duplicação

- [ ] 6.1 Teste: dois ticks após recuperação geram uma execução.

## 7. Validação e revisão

- [ ] 7.1 `go test ./internal/cron/... -short` e `go vet ./internal/cron/...` verdes.
- [ ] 7.2 `go build ./...` verde.
- [ ] 7.3 Executar `self-review` sobre o diff final e registrar métricas antes/depois.
- [ ] 7.4 Deploy NAS e validação ao vivo conforme `AGENTS.md`, somente após aprovação de promoção.