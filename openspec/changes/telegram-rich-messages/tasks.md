# Tarefas — telegram-rich-messages

Estado (2026-12-29): implementado localmente em `feature/telegram-rich-messages`, sem push, sem deploy e sem validação no Telegram.

## 1. Gate de viabilidade
- [x] 1.1 Parâmetros, limites, tags de `html` e campos de `InputRichMessage` lidos na página oficial em 2026-12-29 (URL e data no design). `blocks` e `markdown` não são usados. — Verify: design, seção "Fontes verificadas".
- [x] 1.2 Teste com `httptest` e `telebot.NewBot(Offline)`: payload com thread id e html, e erros 4xx classificados. — Verify: `go test ./internal/telegram -run 'TestSendRichMessagePayload|TestRichRefusal|TestRichMethod|TestRichFlood' -count=1`.
- [ ] 1.3 Suporte mínimo de cliente: decisão de Igor pendente. Até lá a flag fica desligada.
- [x] 1.4 `resendPendingDelivery` lido (`delivery_recovery.go:67`): reenvia as partes pendentes a partir de `NextPart`; resultado incerto só com `/recuperar confirmar` (`:33-40`). — Verify: leitura registrada no design.

## 2. Renderizador e adaptador
- [x] 2.1 `internal/telegram/markdown_rich.go` (allowlist, limites, tabela, lista de tarefas, títulos, código, links http/https) e `markdown.go` (`newMarkdownWith`). — Verify: `go test ./internal/telegram -run 'TestRich' -count=1`.
- [x] 2.2 `internal/telegram/rich_send.go`: `sendRichMessage` sobre `Raw`; `sendRichReply` com fallback em 4xx. Desvio: não implementa `messageSender` (design, decisão 3). — Verify: `TestRichRefusalFallsBackOnceWithReason`, `TestRichMethodMissingFallsBack`, `TestRichFloodFallsBackToClassic`.
- [x] 2.3 Incerteza sem reenvio: conexão caída e resposta ilegível. — Verify: `TestRichDroppedConnectionIsUncertainAndNotResent`, `TestRichUnreadableResponseIsUncertain`.
- [x] 2.4 Cinco amostras (clássico e rico) em `internal/telegram/testdata/rich/`. — Verify: `TestRichSamplesMatchGolden`.

## 3. Integração
- [x] 3.1 `output.go` (`trySendRich`): com a flag desligada, o método novo não é chamado. — Verify: `TestRichFlagOffSendsTodaysClassicRequest`, `TestRichFlagOnSendsOneRichMessage`.
- [x] 3.2 `/usage` como tabela (`rich_usage.go`) com envio rico (`bot_middleware.go`). — Verify: `TestUsageTableRendersAsRichTable`.
- [ ] 3.3 Resultados de cron (`internal/cron/delivery.go`): não feito nesta entrega (design, decisão 9).
- [x] 3.4 `rich_messages` em `AppConfig`, padrão desligado. — Verify: `go test ./internal/config -run TestRichMessagesDefaultOff -count=1`.

## 4. Validação
- [x] 4.1 Checks locais: build, vet, `-short`, race (telegram e config), golangci-lint, openspec, `git diff --check` e bridge inalterado. — Verify: resultados no relatório da sessão.
- [ ] 4.2 Validação viva com a flag ligada, no Telegram e no Rune: depois do deploy, com Igor.
- [ ] 4.3 Respostas longas em mensagens ricas com divisão por bloco (design, decisão 8).

## Seguimentos
- [ ] S.1 Escolha do rico por conteúdo (design, decisão 7).
- [ ] S.2 Cards de aprovação e ativação com HTML rico (fora desta mudança).