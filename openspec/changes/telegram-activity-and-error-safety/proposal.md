# Proposal

## Why

Dois gaps de confiabilidade na surface Telegram (ambos com falhas intermitentes plausíveis no CI; 20 repetições locais passaram, o que não refuta corridas estruturais):

1. **AUR-112 (P2)** — `startChatActionLoop` (`internal/telegram/activity.go`) não verifica `done` antes de cada `Notify`: com ticker e parada simultaneamente prontos, o `select` pode escolher o ticker e disparar uma notificação **após** o `stop()` (flakiness do teste `TestChatActionLoop_SendsRepeatedNotificationsUntilStopped`), e um `Notify` em voo (chamada de rede síncrona) não tem limite observado — o laço só termina quando a rede responder.
2. **AUR-113 (P3)** — `handleCommand` (`internal/telegram/commands_match.go:298-301`) grava o log com `pipelinepkg.RedactSecrets` mas envia ao usuário `fmt.Sprintf("Erro ao executar comando: %v", err)` **cru**: credenciais embutidas em erros de comando vazam para o Telegram. A cadeia `SendErrorWithThread` → `sendErrorWithSender` → `ErrorMessage`/`EscapeHTML` só escapa HTML, não redige segredos — a sanitização é responsabilidade do chamador.

## What Changes

- Laço de ações de chat: verificação de parada antes de cada notificação (e imediata após), garantindo que nenhum trabalho de rede **novo** comece após `stop()`; `stop()` permanece imediato, não bloqueante e idempotente — chamadas em voo terminam sozinhas e nunca são esperadas pelo chamador.
- `handleCommand`: extrair a mensagem de erro visível do usuário numa função dona (`redactedCommandErrorText`) que aplica o mesmo `RedactSecrets` do log antes do envio; causa empacotada preservada.
- Testes determinísticos: laço com sender bloqueado por gate (parada em voo, contagem congelada, sem sleep como única sincronização) e sanitização com credenciais falsas no padrão de fixture existente.
- `SendErrorWithThread`/`sendErrorWithSender` permanecem camada de apresentação (escape HTML + fallback texto puro), sem redação — documentado no design; os demais sítios crus em `bot_middleware.go` ficam registrados como follow-up, fora deste change.

## Capabilities

### New Capabilities
- `telegram-chat-action-indicator`: laço de indicadores de ação de chat (typing/upload/gravação) — notificações repetidas, parada limitada sem trabalho de rede novo e sem bloqueio do chamador em rede.

### Modified Capabilities
- `telegram-command-dispatch`: o requirement "Telegram command matching and dispatch preserve behavior" explicita a sanitização ponta a ponta de erros de comando (mensagem do usuário e log com o mesmo texto redigido; causa empacotada preservada).

## Impact

- Código: `internal/telegram/activity.go`, `internal/telegram/activity_test.go`, `internal/telegram/commands_match.go`, `internal/telegram/commands_boundaries_test.go` (ou `commands_test.go`).
- Chamadores do laço (sem alteração de assinatura): `bootstrap_profile.go:74,107`, `input.go:73,175,202,254,311`, `transport.go:63` (8 sítios, padrão `defer stop()`).
- Sem mudança de protocolo, de interface `actionSender`/`messageSender` ou de dependências.
- Verificação: `go test ./internal/telegram/ -race`, `go build ./...`, `go vet ./...`.
