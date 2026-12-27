## Context

`GetSessionStats` (`internal/bridge/bridge.go:702-720`) trata transporte falho (erro encapsulado), evento `error` (erro textual) e conteúdo vazio (`nil, nil`) de formas diferentes, mas os consumidores não recebem o motivo. Os consumidores verificados são `cmd/aurelia/tui_command_handler.go:31-38`, `cmd/aurelia/tui_handler.go:862`, `internal/telegram/commands_status.go:132-139` e `internal/pipeline/session_lifecycle.go:331-336`.

## Decisions

1. **Tipo do erro.** `internal/bridge/session_stats_error.go` define `SessionStatsError{Kind, Err}` com `Unwrap`. `Kind`: `missing`, `unsupported`, `transient`, `protocol`.
2. **Mapeamento.** Timeout ou cancelamento de contexto e erro de transporte transitório → `transient`. Evento `error` sobre comando não suportado → `unsupported`. Evento `error` sobre sessão não encontrada ou não retomável, e conteúdo vazio → `missing`. JSON inválido → `protocol`. Mensagens de erro do bridge que não casam com nenhum padrão → `protocol`.
3. **Retry.** Só `transient`, até 2 novas tentativas com o mesmo contexto. Os demais kinds falham na primeira resposta.
4. **Orientação ao usuário.**
   - `missing`: informa que a sessão armazenada não tem estatísticas disponíveis e que `/new` inicia uma sessão nova preservando o histórico.
   - `transient` após esgotar tentativas: informa a falha e que pode tentar de novo; sem `/new`.
   - `unsupported` e `protocol`: informa que o uso da sessão não está disponível nesta versão ou a resposta foi inválida; sem `/new` e sem retry. A causa é registrada no log, sem texto bruto ao usuário.
5. **Sem deleção.** Nenhum caminho novo remove sessão; `/new` existente é o único caminho de troca e não é alterado.
6. **Dono das mensagens.** Cada superfície mantém a sua mensagem; o mapeamento `Kind → texto` fica em um helper único no pacote que já expõe o consumidor, para evitar duplicação entre TUI e Telegram.

## Alternatives considered

- Retornar `nil, nil` com um flag: rejeitado; mantém a ambiguidade.
- Recomendar `/new` em todo erro: rejeitado; `unsupported` e `protocol` não são resolvidos por nova sessão.
- Retry infinito: rejeitado; é o estado atual sem saída.
- Apagar sessão como saída: rejeitado; viola preservação de histórico.

## Testes específicos

- `TestGetSessionStatsEmptyContentIsMissingKind` (`internal/bridge`): conteúdo vazio retorna `Kind: missing`, não `nil, nil`.
- `TestGetSessionStatsRetriesOnlyTransient`: `transient` tenta até 3 vezes; `unsupported` e `protocol` tentam uma vez.
- `TestSessionStatsErrorKeepsCause`: `errors.As` e `errors.Is` alcançam a causa.
- `TestUsageMessageGuidanceByKind` (`cmd/aurelia`): `missing` cita `/new` com preservação do histórico; `unsupported` e `protocol` não citam `/new`; `transient` não cita `/new`.
- `TestTelegramUsageGuidanceByKind` (`internal/telegram`): mesma regra no `cmdUsage`.
- `TestStatsErrorDoesNotDeleteSession`: fake de store com contador de deleções igual a zero para todos os kinds.

## Risks

- A mudança do contrato de `nil, nil` exige ajustar todos os consumidores listados na mesma change (grep antes da edição).
- Classificar `missing` pelo texto de erro do bridge é frágil; mitigação: mapear só mensagens conhecidas e cair em `protocol` para o resto.

## Validação

`go test ./internal/bridge/... ./internal/pipeline/... ./cmd/aurelia/... ./internal/telegram/... -short`, `go vet` nos mesmos pacotes e `go build ./...`.