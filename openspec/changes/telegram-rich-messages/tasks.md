# Tasks — telegram-rich-messages

Todas as tarefas estão abertas: change apenas planejada, sem implementação aprovada.

## 1. Gate de viabilidade

- [ ] 1.1 Parcial (29/12/2026): parâmetros e limite de `sendRichMessage` lidos na página oficial. Falta ler o formato `blocks` e as opções de formatação, e registrar a fonte no design — Done: formato e limites completos registrados — Verify: leitura registrada com URL e data.
- [ ] 1.2 Teste com `httptest` e `telebot.NewBot` apontando para servidor fake: confirma método, payload, extração de `*telebot.Message` e o comportamento de `extractOk` com flood — Done: teste passa e a diferença de flood é registrada — Verify: `go test ./internal/telegram -run TestRichRawGate -count=1`.
- [ ] 1.3 Decidir o suporte mínimo de cliente e registrar a decisão; sem decisão, a flag fica desligada — Done: registro no design — Verify: decisão escrita de Igor.
- [ ] 1.4 Ler `resendPendingDelivery` (`internal/telegram/delivery_recovery.go:67`) e registrar se ele repete partes incertas — Done: achado registrado — Verify: leitura do corpo da função.

## 2. Adaptador

- [ ] 2.1 Criar `internal/telegram/rich_sender.go` (create): implementa `Send` sobre `Raw` e `extractMessage` — Done: erros de flood e de falha definitiva classificados pelas funções existentes — Verify: `go test ./internal/telegram -run TestRichSenderMapsErrors -count=1`.
- [ ] 2.2 Criar `internal/telegram/rich_fallback.go` (create): fallback HTML só em rejeição de formato, com log de motivo — Done: log presente em teste — Verify: `go test ./internal/telegram -run TestRichFallbackLogsReason -count=1`.
- [ ] 2.3 Regra de incerteza: resultado incerto não reenvia em HTML — Done: regressão para duplicidade — Verify: `go test ./internal/telegram -run TestRichUncertainNoResend -count=1`.

## 3. Integração

- [ ] 3.1 `internal/telegram/output.go` (edit): seleção de sender pela flag — Done: flag desligada não chama o método novo — Verify: `go test ./internal/telegram -run TestSendReplyRichFlag -count=1`.
- [ ] 3.2 `internal/cron/delivery.go` (edit): resultado de agendamento pelo sender injetado — Done: texto de agendamento preservado — Verify: `go test ./internal/cron -run TestDeliveryRich -count=1`.
- [ ] 3.3 `internal/config` (edit): flag `rich_messages` com padrão desligado — Done: padrão testado — Verify: `go test ./internal/config -run TestRichMessagesDefault -count=1`.

## 4. Validação

- [ ] 4.1 `go test ./... -short`, `go vet ./...`, `openspec validate telegram-rich-messages --strict` e o self-review — Done: resultados reais anexados — Verify: comandos citados.
- [ ] 4.2 Validação live no NAS com a flag ligada, pelo Telegram e pelo Rune — Done: Igor confirma formatação e ausência de duplicidade — Verify: `make deploy` e teste manual.

## Decisões em aberto

Ver a seção "Decisões em aberto" de `proposal.md`. Nenhuma decisão aqui está aprovada.