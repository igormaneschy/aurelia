## Context

`GetSessionStats` (`internal/bridge/bridge.go:702-720`) trata transporte falho (erro encapsulado), evento `error` (erro textual) e conteúdo vazio (`nil, nil`) de formas diferentes, mas os consumidores não recebem o motivo. Os consumidores verificados são `cmd/aurelia/tui_command_handler.go:31-38`, `cmd/aurelia/tui_handler.go:862`, `internal/telegram/commands_status.go:132-139` e `internal/pipeline/session_lifecycle.go:331-336`.

## Decisions

1. **Tipo do erro.** `internal/bridge/session_stats_error.go` define `SessionStatsError{Kind, Err}` com `Unwrap`. `Kind`: `missing`, `unsupported`, `transient`, `protocol`.
2. **Mapeamento.** Timeout, cancelamento de contexto, `errTooManyStreams` e stream fechado sem evento terminal (processo encerrado, com ou sem evento não terminal antes) → `transient`. Evento `error` com código `session_resume_missing` e conteúdo vazio → `missing`. JSON inválido, evento `error` sem código e falhas locais de validação, marshal ou tamanho → `protocol`. Nenhum caminho produz `unsupported` hoje: o bundle é embutido e versionado junto com o binário Go, e rejeições do bridge sem código caem em `protocol`. Não foi adicionado código novo do bridge para isso. Nenhuma decisão usa texto de erro.
   - Abertura de sessão explícita (`SessionManager.open`, PI SDK 1.11.0, `_setSessionFile` em `session-manager.js`): só a falha com causa sem errno ou com `ENOENT`/`ENOTDIR` vira `missing` em stats. Errnos de E/S (`EACCES`, `EIO`, `EMFILE`, ...) viram erro sem código → `protocol`, porque a sessão pode abrir depois. A consulta (`terminalErrorEvent`) mantém o código para toda falha de abertura. Conteúdo que não é uma sessão válida (arquivo não-vazio sem entradas de sessão, incluindo cabeçalho inválido, porque `loadEntriesFromFile` devolve `[]`) faz o SDK lançar um `Error` simples, sem errno: esse é o caminho de `missing`, testado com o SDK real. Linhas JSON malformadas depois de um cabeçalho válido são ignoradas e o arquivo abre, com estatísticas possivelmente incompletas (fora do escopo). Arquivo vazio é reinicializado pelo SDK com um cabeçalho novo, sem erro.
3. **Retry.** Só `transient`, até 2 novas tentativas com o mesmo contexto e backoff curto (milissegundos). Contexto expirado ou cancelado não é repetido: a função retorna na hora. Os demais kinds falham na primeira resposta.
4. **Orientação ao usuário.**
   - `missing`: informa que a sessão armazenada não tem estatísticas disponíveis e que `/new` inicia uma sessão nova preservando o histórico.
   - `transient` após esgotar tentativas: informa a falha e que pode tentar de novo; sem `/new`.
   - `unsupported` e `protocol`: informa que o uso da sessão não está disponível nesta versão ou a resposta foi inválida; sem `/new` e sem retry. A causa é registrada no log, sem texto bruto ao usuário.
5. **Sem deleção.** Nenhum caminho novo remove sessão; `/new` existente é o único caminho de troca e não é alterado.
6. **Dono das mensagens.** Cada superfície mantém a sua chamada, mas o texto `Kind → mensagem` é uma única função, `bridge.SessionStatsMessage`, em `internal/bridge`: é o pacote que define `Kind`, e TUI e Telegram já o importam, sem ciclo nem pacote novo.

## Alternatives considered

- Retornar `nil, nil` com um flag: rejeitado; mantém a ambiguidade.
- Recomendar `/new` em todo erro: rejeitado; `unsupported` e `protocol` não são resolvidos por nova sessão.
- Retry infinito: rejeitado; é o estado atual sem saída.
- Apagar sessão como saída: rejeitado; viola preservação de histórico.

## Testes específicos

- `TestGetSessionStatsEmptyContentIsMissingKind` (`internal/bridge`): conteúdo vazio retorna `Kind: missing`, não `nil, nil`.
- `TestRetrySessionStats_*` (`internal/bridge`): `transient` tenta 3 vezes no total; `unsupported`, `missing` e `protocol` tentam uma; contexto expirado não repete.
- `TestSessionStatsErrorKeepsCause` e `TestGetSessionStatsOnce_CanceledContextIsTransient` (`internal/bridge`): `errors.As` e `errors.Is` alcançam a causa.
- `TestSessionStatsMessageByKind` (`internal/bridge`): `/new` só em `missing`; `Tente novamente` só em `transient`; sem causa bruta. Usado pela TUI e pelo Telegram.
- `TestUsageMessageGuidanceByKind` (`cmd/aurelia`) e `TestTelegramUsageGuidanceByKind` (`internal/telegram`): bridge real com stub `.mjs` (`bridge.New`): `missing` (código e conteúdo vazio), `protocol` e `transient` (contexto cancelado na TUI; processo que sai antes da resposta no Telegram). `/new` só em `missing`. O log registra kind e causa redigida.
- `keepsResumeMissingCodeOnStatsFailure` (`bridge/session-lifecycle.test.ts`): o código `session_resume_missing` chega ao evento de erro do stats.
- Não remoção de sessão: `TestStatsErrorDoesNotDeleteSession` (`internal/telegram`) usa o store persistente real (`session.NewPersistentStore`) em diretório temporário e um arquivo de sessão real; após cada falha, o ponteiro da sessão e o conteúdo do arquivo permanecem inalterados. Não há contador de deleção em fake.

## Risks

- A mudança do contrato de `nil, nil` exige ajustar todos os consumidores listados na mesma change (grep antes da edição).
- Um `missing` real sem o código estruturado cairia em `protocol` (sem `/new`). Mitigação: o caminho de sessão ausente em `get-session-stats` passa a emitir `session_resume_missing` (`bridge/index.ts`), coberto por teste TS.

## Validação

`go test ./internal/bridge/... ./internal/pipeline/... ./cmd/aurelia/... ./internal/telegram/... -short`, `go vet` nos mesmos pacotes e `go build ./...`.