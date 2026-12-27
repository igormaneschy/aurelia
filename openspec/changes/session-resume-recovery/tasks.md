## 1. Localização e caracterização

- [ ] 1.1 Confirmar por grep o comando Telegram que chama `cmdUsage` (`internal/telegram/commands_status.go:118`) e todos os consumidores de `GetSessionStats` (`cmd/aurelia/tui_command_handler.go:31`, `cmd/aurelia/tui_handler.go:862`, `internal/telegram/commands_status.go:132`, `internal/pipeline/session_lifecycle.go:331`).
- [ ] 1.2 Teste de caracterização do comportamento atual com conteúdo vazio em `internal/bridge`.

## 2. Erro tipado

- [ ] 2.1 Criar `internal/bridge/session_stats_error.go` com `SessionStatsError`, `Kind` e `Unwrap`.
- [ ] 2.2 Editar `GetSessionStats` (`internal/bridge/bridge.go:702-720`) para mapear os quatro kinds; conteúdo vazio vira `missing`.
- [ ] 2.3 Testes de mapeamento e de `errors.As`/`errors.Is`.

## 3. Retry limitado

- [ ] 3.1 Retry somente para `transient`, máximo de duas novas tentativas, com contexto preservado.
- [ ] 3.2 Testes de contagem de tentativas por kind.

## 4. Mensagens e consumidores

- [ ] 4.1 Helper único `Kind → texto` no pacote consumidor escolhido na tarefa 1.1.
- [ ] 4.2 Ajustar `cmd/aurelia/tui_command_handler.go` (`handleTUIUsage`, linhas ~31-38) e `cmd/aurelia/tui_handler.go:862`.
- [ ] 4.3 Ajustar `internal/telegram/commands_status.go` (`cmdUsage`, linhas ~132-139).
- [ ] 4.4 Ajustar `internal/pipeline/session_lifecycle.go` (linhas ~331-336) ao erro tipado.
- [ ] 4.5 Testes de orientação por kind em `cmd/aurelia` e `internal/telegram`: `/new` só em `missing`.

## 5. Garantias

- [ ] 5.1 Teste: nenhum kind remove sessão (contador de deleções no fake).
- [ ] 5.2 Teste: mensagens não expõem caminho completo nem texto bruto do bridge.

## 6. Validação e revisão

- [ ] 6.1 Pacotes `bridge`, `pipeline`, `cmd/aurelia`, `telegram` com `go test -short` e `go vet` verdes.
- [ ] 6.2 `go build ./...` verde.
- [ ] 6.3 `self-review` sobre o diff final com métricas antes/depois.
- [ ] 6.4 Deploy NAS e validação ao vivo somente após aprovação de promoção.