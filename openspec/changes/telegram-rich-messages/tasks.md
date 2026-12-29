# Tarefas — telegram-rich-messages

Estado (2026-12-29): implementado localmente em `feature/telegram-rich-messages`, sem push, sem deploy e sem validação no Telegram.

## 1. Gate de viabilidade
- [x] 1.1 Parâmetros, limites, tags de `html`, quebra de linha e campos de `InputRichMessage` lidos na página oficial em 2026-12-29. `blocks` e `markdown` não são usados. — Verify: design, seção "Fontes verificadas".
- [x] 1.2 Teste com `httptest` e `telebot.NewBot(Offline)`: payload com thread id e html, e erros 4xx classificados. — Verify: `go test ./internal/telegram -run 'TestSendRichMessagePayload|TestRichRefusal|TestRichMethod|TestRichFlood' -count=1`.
- [ ] 1.3 Suporte mínimo de cliente: decisão de Igor pendente. Até lá a flag fica desligada.
- [x] 1.4 `resendPendingDelivery` lido (`delivery_recovery.go:67`): reenvia as partes pendentes a partir de `NextPart`; resultado incerto só com `/recuperar confirmar` (`:33-40`).

## 2. Renderizador e adaptador
- [x] 2.1 `internal/telegram/markdown_rich.go` (allowlist, limites, `<br>` para quebras, tabela, lista de tarefas, títulos, código, links http/https) e `markdown.go` (`newMarkdownWith`). — Verify: `go test ./internal/telegram -run 'TestRich' -count=1`.
- [x] 2.2 `internal/telegram/rich_send.go`: `sendRichMessage` sobre `Raw`; `sendRichReply(ctx, target, md)` com redação, regra de conteúdo, fallback em 4xx e espera do 429. Desvio: não implementa `messageSender` (design, decisão 4).
- [x] 2.3 Incerteza sem reenvio: conexão caída e resposta ilegível. — Verify: `TestRichDroppedConnectionIsUncertainAndNotResent`, `TestRichUnreadableResponseIsUncertain`.
- [x] 2.4 Cinco amostras (clássico e rico) em `internal/telegram/testdata/rich/`. — Verify: `TestRichSamplesMatchGolden`.
- [x] 2.5 Quebras de linha sem `\n` fora de `pre`/`code`. — Verify: `TestRichNewlinesOnlyInsidePre`, `TestRichSoftAndHardBreaksUseBR`.
- [x] 2.6 Regra de conteúdo (design, decisão 9). — Verify: `TestRichWorthSendingRule`, `TestRichTriggersUseOneRichMessage`, `TestRichPlainReplyKeepsClassicRequest`.
- [x] 2.7 429 espera o `retry_after` antes do envio clássico; cancelamento na espera não envia. — Verify: `TestRichRateLimitWaitsBeforeClassic`, `TestRichRateLimitCancelledWaitLeavesClassicToReport`.
- [x] 2.8 Redação no ponto de entrada rico. — Verify: `TestRichPayloadIsRedacted`.
- [x] 2.9 Contexto cancelado não envia nada pelo rico. — Verify: `TestRichCancelledContextSendsNothing`.

## 3. Integração
- [x] 3.1 `output.go` chama `trySendRich` (definido em `rich_send.go`) antes do caminho clássico. Flag desligada não chama o método novo. — Verify: `TestRichFlagOffSendsTodaysClassicRequest`, `TestRichFlagOnSendsOneRichMessage`.
- [x] 3.2 Incerteza no chat: partes clássicas pendentes, sem reenvio, só com `/recuperar confirmar`. — Verify: `TestRichUncertainChatReplyStoresPendingAndResendsOnlyOnConfirm`.
- [x] 3.3 `/usage` como tabela (`rich_usage.go`) com envio rico (`bot_middleware.go`). — Verify: `TestUsageTableRendersAsRichTable`.
- [ ] 3.4 Resultados de cron (`internal/cron/delivery.go`): não feito (design, decisão 12).
- [x] 3.5 `rich_messages` em `AppConfig`, padrão desligado. — Verify: `go test ./internal/config -run TestRichMessagesDefaultOff -count=1`.

## 4. Validação
- [x] 4.1 Checks locais: build, vet, `-short`, race (telegram e config), golangci-lint, openspec, `git diff --check` e bridge inalterado. — Verify: resultados no relatório da sessão.
- [ ] 4.2 Validação viva com a flag ligada, no Telegram e no Rune: depois do deploy, com Igor.
- [ ] 4.3 Respostas longas em mensagens ricas com divisão por bloco (design, follow-ups).

## Seguimentos
- [ ] S.1 Confirmar se `<hr>` conta como bloco na contagem de 500 (design, follow-ups).
- [ ] S.2 Cron e cards de aprovação e ativação com HTML rico (fora desta mudança).