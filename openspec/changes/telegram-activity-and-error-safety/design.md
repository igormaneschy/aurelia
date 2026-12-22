# Design

## Context

Ver proposal.md — Why. Estado verificado no código (base `f299113`):

- `startChatActionLoop` (`internal/telegram/activity.go`, 61 linhas): goroutine com `recover`; `notify()` síncrono imediato, depois `for { select { case <-ticker.C: notify(); case <-done: return } }`. `notify` chama `sender.Notify(...)` (rede) ignorando erro. Parada = `once.Do(close(done))`, não bloqueante. Sem verificação de `done` antes de `notify`.
- Teste existente `TestChatActionLoop_SendsRepeatedNotificationsUntilStopped` (`activity_test.go:33`): `fakeActionSender` não bloqueante; asserção pós-parada depende de `time.Sleep(40ms)` — com ticker (15ms) e `done` ambos prontos, o `select` aleatório pode disparar mais um `notify` após `stop()` → flake plausível de CI.
- 8 chamadores, todos `stop := startChatActionLoop(...)` + `defer stop()`/`stop()`: `bootstrap_profile.go:74,107`, `input.go:73,175,202,254,311`, `transport.go:63`.
- `handleCommand` (`commands_match.go:287-305`): log com `pipelinepkg.RedactSecrets(err.Error())`; envio com `SendErrorWithThread(bc.bot, c.Chat(), fmt.Sprintf("Erro ao executar comando: %v", err), threadID)` — cru.
- Cadeia de envio confirmada: `SendErrorWithThread` (`output.go:219`) → `sendErrorWithSender` (`output.go:223-238`) → `ErrorMessage` (`format.go:25-27`: título + `EscapeHTML(body)`); fallback texto puro `title+"\n\n"+errMsg`. Nenhum elo redige segredos → redação é responsabilidade do chamador.
- Testes existentes relevantes (`commands_boundaries_test.go`): "handler error preserves wrapped cause" (:235, fixa que a causa empacotada é preservada), "dispatch log sanitizer removes credentials" (:256, fixa que `RedactSecrets` limpa bearer/`sk-`/`ghp_` e produz marcador `REDACTED`), fixtures de credenciais falsas via `strings.Repeat` (não disparam scanners), `newTestTelegramContext` para dispatch.
- `RedactSecrets` (`internal/pipeline/redaction.go:98`): padrões de prefixo (chaves de API, nuvem, GitHub, provedores de IA) + regex de linha (Authorization, private keys, JSON).

## Goals / Non-Goals

**Goals:**
- Nenhum trabalho de rede novo no laço de ações de chat após o pedido de parada; parada imediata, idempotente e não bloqueante para o chamador.
- Erros de comando visíveis ao usuário sanitizados com o mesmo `RedactSecrets` do log, ponta a ponta (HTML e fallback).
- Testes determinísticos: gate por channel em vez de sleep como única sincronização.

**Non-Goals:**
- Cancelar chamadas `Notify` em voo (telebot v3 não aceita `context` em `Notify`; em voo termina sozinha).
- Alterar a interface `actionSender`/`messageSender`, os 8 chamadores ou a assinatura de `startChatActionLoop`.
- Sanitizar os demais sítios crus de `bot_middleware.go` (~10 chamadas `err.Error()` cru) — registrado como follow-up, fora deste change P2/P3.
- Redesenhar `SendErrorWithThread`/`ErrorMessage` ou o fallback de envio.

## Decisions

- **D1 — verificação de parada antes de cada `notify`** (dono: `startChatActionLoop` em `activity.go`). `select { case <-done: return; default: }` imediatamente antes de cada `sender.Notify` (incluindo a primeira), cobrindo a corrida ticker-vs-stop. `stop()` permanece `once.Do(close(done))`: O(1), não bloqueante, idempotente. Chamada em voo nunca é esperada — o laço retorna na iteração seguinte; nada no caminho de parada depende da rede. Alternativas rejeitadas: (a) `stop()` esperando a saída do goroutine com deadline — os 8 chamadores usam `defer stop()` em handlers; bloquear o handler em rede lenta piora a UX e `Notify` não é cancellable; (b) `Notify` com `context` — exigiria mudar `actionSender` e não existe variante com ctx no telebot v3.
- **D2 — testes do laço com sender bloqueado por gate** (dono: `activity_test.go`). Fake cujo `Notify` bloqueia num channel até o teste liberar; asserções: `stop()` retorna em limite mensurável via channel (não sleep como única sincronização), contagem de `Notify` congelada após liberar o gate, nenhuma chamada com timestamp posterior à parada, saída do goroutine inferida pela contagem estável em espera limitada (vazamento manifestaria contagem crescente). Teste existente mantido verde.
- **D3 — `redactedCommandErrorText(err error) string` como dona da mensagem de erro do usuário** (dono: `commands_match.go`). `handleCommand` passa a enviar `redactedCommandErrorText(err)` (= `pipelinepkg.RedactSecrets` sobre `fmt.Sprintf("Erro ao executar comando: %v", err)`); o log permanece como está. Função pura → teste determinístico sem bot nem rede. A redação antes da formatação cobre os dois caminhos de `sendErrorWithSender` (HTML e fallback texto puro), pois ambos recebem a string já redigida.
- **D4 — `SendErrorWithThread`/`sendErrorWithSender`/`ErrorMessage` permanecem camada de apresentação** (escape HTML + fallback), sem redação própria. Conferência ponta a ponta registrada: err → composição → `RedactSecrets` (chamador) → `ErrorMessage`/`EscapeHTML` → `Send`; o mesmo vale para o fallback texto puro. Redigir no centro mudaria o comportamento de ~10 chamadores existentes (fora do escopo P3) — follow-up registrado.
- **Fronteira de teste:** pacote `internal/telegram`; reusar fixtures (`newTestTelegramContext`, padrão `strings.Repeat` para credenciais falsas); `go test -race` para o laço.

## Risks / Trade-offs

- [D1 não cancela `Notify` em voo] → contrato aceito: nenhuma atividade **nova** após parada; em voo termina sozinha e não é repetida. Teste D2 fixa o congelamento.
- [ Flake do teste existente pode persistir se a causa real do CI for outra] → rodar `go test ./internal/telegram/ -race -count=20` (mesmo padrão de evidência das 20 repetições locais); a verificação de parada remove a janela ticker-vs-stop conhecida.
- [D3 muda o texto enviado quando há segredo] → exatamente o comportamento exigido pelo requirement ("sem expor segredo"); sem segredo, `RedactSecrets` é identidade e o texto é inalterado (causa empacotada preservada — teste existente verde).
- [Demais sítios crus em `bot_middleware.go` continuam] → follow-up explícito na seção Workflow; este change não os toca (escopo P3).

## Open Questions

(Nenhuma — decisões resolvíveis com o código atual.)
