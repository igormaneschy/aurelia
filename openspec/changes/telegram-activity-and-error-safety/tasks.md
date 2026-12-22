# Tasks

## 1. Laço de ações de chat (AUR-112)

- [x] 1.1 Adicionar verificação de parada antes de cada `notify` em `startChatActionLoop` — Files: `internal/telegram/activity.go` (edit) — Done: `select { case <-done: return; default: }` antes de cada `sender.Notify` (incluindo a primeira); `stop()` permanece `once.Do(close(done))` O(1) e não bloqueante; nenhuma chamada de nova assinatura ou de chamador — Verify: `go build ./... && go vet ./internal/telegram/` — Reqs: Requirement "Chat action loop notifies repeatedly and stops without new network work"; design D1
- [x] 1.2 Teste determinístico de parada em voo com sender bloqueado por gate — Files: `internal/telegram/activity_test.go` (edit) — Done: fake com `Notify` bloqueado em channel; asserções: `stop()` retorna em limite mensurável via channel, nenhuma notificação iniciada após a parada (contagem congelada após liberar o gate, espera limitada sem sleep como única sincronização), `stop()` duplo sem pânico — Verify: `go test ./internal/telegram/ -run 'ChatActionLoop' -race -count=10 -v` — Reqs: cenários "No new notification after stop", "Stop returns immediately while a notification is in flight" e "Stop is idempotent"; design D2
- [x] 1.3 Teste existente de notificações repetidas permanece verde — Files: `internal/telegram/activity_test.go` (edit se necessário para sincronização determinística) — Done: `TestChatActionLoop_SendsRepeatedNotificationsUntilStopped` passa sem sleep como única sincronização — Verify: `go test ./internal/telegram/ -run 'ChatActionLoop' -race -count=20` — Reqs: cenário "Repeated notifications until stopped"

## 2. Sanitização de erros de comando (AUR-113)

- [x] 2.1 Extrair `redactedCommandErrorText(err error) string` e usá-la no envio de `handleCommand` — Files: `internal/telegram/commands_match.go` (edit) — Done: `SendErrorWithThread` recebe `pipelinepkg.RedactSecrets` sobre a mensagem composta; log inalterado; `SendErrorWithThread`/`sendErrorWithSender`/`ErrorMessage` não alterados — Verify: `go build ./... && go vet ./internal/telegram/` — Reqs: Requirement modificado "Telegram command matching and dispatch preserve behavior"; design D3/D4
- [x] 2.2 Teste de fronteira da sanitização ponta a ponta — Files: `internal/telegram/commands_boundaries_test.go` (edit) — Done: erro com credenciais falsas (padrão `strings.Repeat`, bearer/`sk-`/`ghp_`) → texto enviado sem segredos, com marcador `REDACTED`, causa empacotada preservada; asserção de que o mesmo texto satisfaz os dois caminhos de envio (string única pré-redigida) — Verify: `go test ./internal/telegram/ -run 'Sanitiz|sanitizer|Dispatch|Command' -v` — Reqs: cenário "Command error with embedded credentials is sanitized end to end"; design D3
- [x] 2.3 Testes existentes de contrato de erro permanecem verdes — Files: — — Done: "handler error preserves wrapped cause" e "dispatch log sanitizer removes credentials" passam sem edição — Verify: `go test ./internal/telegram/ -run 'Boundaries|Contract' -v` — Reqs: contrato testado (Context)

## 3. Validação do pacote

- [x] 3.1 Suíte `internal/telegram` sob race e repetição — Files: — — Done: nenhuma falha em repetições — Verify: `go test ./internal/telegram/ -race -count=20` — Reqs: todos os requirements
- [x] 3.2 Build e vet do projeto inteiro — Files: — — Done: exit 0 sem warnings novos — Verify: `go build ./... && go vet ./...` — Reqs: impacto da proposal

## Workflow follow-up

- Follow-up registrado (fora deste change): auditar os ~10 sítios crus de `err.Error()` em `bot_middleware.go` (ex.: linhas 258, 315, 326, 337, 370, 396, 402, 541, 729, 735) quanto a sanitização ponta a ponta; possível change futuro centralizando redação em `SendErrorWithThread`.
- Bump de versão + entrada em `CHANGELOG.md` apenas com aprovação de Igor (TBD; aguardar OK).
- `make deploy` no apply (Telegram roda no daemon NAS) e validação ao vivo (mensagem de teste) antes da promoção a `stable/*`.
