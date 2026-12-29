## 1. Localização e caracterização

- [x] 1.1 Confirmar por grep o comando Telegram que chama `cmdUsage` (`internal/telegram/commands_status.go:118`) e todos os consumidores de `GetSessionStats` (`cmd/aurelia/tui_command_handler.go:31`, `cmd/aurelia/tui_handler.go:862`, `internal/telegram/commands_status.go:132`, `internal/pipeline/session_lifecycle.go:331`). — grep: consumers are tui_command_handler.go:31, tui_handler.go:862, commands_status.go:132 (/usage → cmdUsage via bot_middleware.go:324), session_lifecycle.go:336
- [x] 1.2 Teste de caracterização do comportamento atual com conteúdo vazio em `internal/bridge`. — baseline TestBridge_GetSessionStats_EmptyContent asserted nil,nil at b387138; now asserts kind missing

## 2. Erro tipado

- [x] 2.1 Criar `internal/bridge/session_stats_error.go` com `SessionStatsError`, `Kind` e `Unwrap`. — internal/bridge/session_stats_error.go
- [x] 2.2 Editar `GetSessionStats` (`internal/bridge/bridge.go:702-720`) para mapear os quatro kinds; conteúdo vazio vira `missing`. — parseSessionStatsEvent / statsTransportKind
- [x] 2.3 Testes de mapeamento e de `errors.As`/`errors.Is`. — TestSessionStatsErrorKeepsCause, TestBridge_GetSessionStats_ResumeMissingCodeIsMissing, TestStatsTransportKind

## 3. Retry limitado

- [x] 3.1 Retry somente para `transient`, máximo de duas novas tentativas, com contexto preservado. — retrySessionStats: 2 retries, same context, no retry on expired context
- [x] 3.2 Testes de contagem de tentativas por kind. — TestRetrySessionStats_* (RetriesTransientTwice, NonTransientIsNotRetried, ExpiredContextIsNotRetried)

## 4. Mensagens e consumidores

- [x] 4.1 Helper único `Kind → texto` no pacote consumidor escolhido na tarefa 1.1. — bridge.SessionStatsMessage
- [x] 4.2 Ajustar `cmd/aurelia/tui_command_handler.go` (`handleTUIUsage`, linhas ~31-38) e `cmd/aurelia/tui_handler.go:862`. — tui_command_handler.go handleTUIUsage; tui_handler.go log kind only
- [x] 4.3 Ajustar `internal/telegram/commands_status.go` (`cmdUsage`, linhas ~132-139). — commands_status.go cmdUsage; log kind only
- [x] 4.4 Ajustar `internal/pipeline/session_lifecycle.go` (linhas ~331-336) ao erro tipado. — classifyLifecycleStatsError → session_missing; TestApplyLifecycle_StatsErrorClasses/missing_session
- [x] 4.5 Testes de orientação por kind em `cmd/aurelia` e `internal/telegram`: `/new` só em `missing`. — `TestUsageMessageGuidanceByKind` (cmd/aurelia, driving `handleTUIUsage`) and `TestTelegramUsageGuidanceByKind` (internal/telegram, driving `cmdUsage`), real stub bridge via `bridge.New`: missing (coded and empty), protocol, transient (canceled parent in TUI; process exit in Telegram); plus `TestSessionStatsMessageByKind` for the texts. `unsupported` has no producer, covered by the helper test only.

## 5. Garantias

- [x] 5.1 Teste: nenhum kind remove a sessão armazenada nem o arquivo de sessão: store persistente real em diretório temporário; após cada falha, o ponteiro e o conteúdo do arquivo permanecem. — `TestStatsErrorDoesNotDeleteSession` in internal/telegram (cmdUsage) and cmd/aurelia (handleTUIUsage + fillTUIProjectUsage), modes missing_code, empty, protocol, exit_before_reply, exit_mid_request.
- [x] 5.2 Teste: mensagens não expõem caminho completo nem texto bruto do bridge. — TestSessionStatsMessageByKind: no path, cause or raw bridge text

## 6. Validação e revisão

- [x] 6.1 Pacotes `bridge`, `pipeline`, `cmd/aurelia`, `telegram` com `go test -short` e `go vet` verdes. — closing round: `go build ./...` exit 0; `go vet ./...` exit 0; `go test ./... -short -count=1` exit 0 twice (34 packages ok each; 75 s and 90 s); `npm run typecheck` exit 0; `npm test` exit 0 (881 pass, 0 fail); session-lifecycle.test.ts 16/16 including the real-SDK non-session test.
- [x] 6.2 `go build ./...` verde. — exit 0 (closing round).
- [x] 6.3 `self-review` sobre o diff final com métricas antes/depois. — closing round, quality_diff HEAD vs worktree: production files unchanged this round (checksums compared with the start-of-round snapshot); prod net +203 (7071→7274) as in the previous round; gross added production ≈231 (over the 220 limit by ≈11, as reported before). Test lines 3325→4019. Flagged files: bridge/session-lifecycle.test.ts, internal/bridge/bridge_test.go. New functions max CCN 7; longest 17 lines.
- [x] 6.4 Deploy NAS e validação ao vivo somente após aprovação de promoção. — 2026-12-29: `make deploy` do commit af67fe0 (deploy-id 20261229T111121Z-393bf404), exit 0, sem rollback. Serviço `aurelia.service` ativo e em execução, `NRestarts=0` após o restart de 11:11 UTC; SHA-256 do binário instalado igual ao build local. Telegram confirmado pelo responsável em teste ao vivo. Cliente desktop (Rune): `/usage` antes de qualquer conversa retornou "Nenhuma sessão ativa ainda"; mensagem curta obteve resposta; `/usage` depois mostrou contexto, custo e número de respostas reais. Casos de falha (sessão ausente, falha de abertura por E/S, retry transitório) cobertos por testes automatizados e não provocados ao vivo.

## Notas de verificação (closing round)
- `TestSchedulerRecordsCanceledExecution` (internal/cron, falha única relatada pelo revisor): 20/20 aprovado no branch (0.10–0.12 s por execução) e 20/20 no base `b387138` em worktree temporária detached, removida depois; as duas rodadas completas de `go test ./... -short` passaram. Não reproduzido; sem alteração no teste.
- SDK PI 1.11.0: conteúdo não-vazio sem entradas de sessão lança `Error` simples (sem errno) em `_setSessionFile`; teste real em `bridge/session-lifecycle.test.ts` com HOME temporário.
- `docs/OBSERVABILITY.md`: consulta de integridade verificada no SQLite 3.54 com linhas sintéticas: a versão nova conta `session_missing=1` e `invalid_err=1`; a versão anterior contava o mesmo valor como inválido (`invalid_err=2`).