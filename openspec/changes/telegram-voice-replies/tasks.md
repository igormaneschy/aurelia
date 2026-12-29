# Tasks — telegram-voice-replies

Todas as tarefas estão abertas: change apenas planejada, sem implementação aprovada.

## 1. Amostras e escolha (gate antes do código)

- [ ] 1.1 Gerar duas amostras pt-BR (`microsoft/mai-voice-2.1-flash` e `hexgrad/kokoro-82m`) com um texto fixo de três parágrafos, fora do repositório, e enviar a Igor para escolha — Done: dois MP3 ouvidos e escolha registrada no design — Verify: `ffprobe` nos dois arquivos (se disponível) e aprovação escrita de Igor.
- [ ] 1.2 Confirmar a unidade de preço (caractere ou token), a qualidade de cada voz e o endpoint `POST /api/v1/audio/speech`. A listagem pública já confirma os dois modelos e as vozes (29/12/2026); o restante fica não verificado até esta tarefa — Done: fonte e data no design — Verify: documentação do OpenRouter e amostra ouvida.
- [ ] 1.3 Confirmar, no módulo `gopkg.in/telebot.v3@v3.3.8` em cache, o tipo de mensagem de voz e os formatos aceitos pela Bot API — Done: referência de arquivo e linha no design — Verify: `grep -n "type Voice" "$(go env GOMODCACHE)/gopkg.in/telebot.v3@v3.3.8/media.go"`.

## 2. Pacote `pkg/tts`

- [ ] 2.1 Criar `pkg/tts/tts.go` (create): interface `Synthesizer` e erros tipados sem segredos — Done: interface sem dependência de telebot — Verify: `go test ./pkg/tts -run TestSynthesizerContract -count=1`.
- [ ] 2.2 Criar `pkg/tts/openrouter.go` (create): cliente HTTP com timeout e limite de bytes da resposta — Done: servidor fake `httptest` cobre sucesso, timeout e resposta grande — Verify: `go test ./pkg/tts -run TestOpenRouterSynthesizer -count=1`.
- [ ] 2.3 Criar `pkg/tts/mp3check.go` (create): valida cabeçalho MP3 e tamanho máximo — Done: aceita ID3 e frame sync; rejeita texto puro — Verify: `go test ./pkg/tts -run TestValidateMP3 -count=1`.

## 3. Preparação do texto

- [ ] 3.1 Criar `internal/telegram/voice_text.go` (create): Markdown para texto falável, sem código, tabelas nem URLs; redação antes do limite — Done: teste de regressão prova que um segredo cortado não passa — Verify: `go test ./internal/telegram -run TestVoiceTextRedactsBeforeTruncate -count=1`.

## 4. Comando, envio e configuração

- [ ] 4.1 Criar `internal/telegram/commands_voice.go` (create): `/voz` liga a resposta em áudio por pedido — Done: pedido sem `/voz` não chama o provedor — Verify: `go test ./internal/telegram -run TestVoiceCommand -count=1`.
- [ ] 4.2 Criar `internal/telegram/voice_reply.go` (create): envia o áudio depois do texto, sem tocar em `DeliveryResult` — Done: falha de voz não altera o resultado do texto; incerteza não reenvia — Verify: `go test ./internal/telegram -run 'TestVoiceFailureDoesNotBlockText|TestVoiceNoResendAfterUncertain' -count=1`.
- [ ] 4.3 `internal/config` (edit): opções `voice_reply` (padrão desligado) e limites — Done: padrões testados — Verify: `go test ./internal/config -run TestVoiceConfigDefaults -count=1`.
- [ ] 4.4 `cmd/aurelia/app.go` (edit): wiring do sintetizador — Done: compila — Verify: `go build ./...`.

## 5. Validação

- [ ] 5.1 Rodar `go test ./... -short`, `go vet ./...`, `openspec validate telegram-voice-replies --strict` e o self-review — Done: resultados reais anexados — Verify: comandos citados.
- [ ] 5.2 Validação live no NAS após aprovação, com uma resposta em pt-BR ouvida por Igor — Done: Igor confirma — Verify: `make deploy` e teste no Telegram.

## Decisões em aberto

Ver a seção "Decisões em aberto" de `proposal.md`. Nenhuma decisão aqui está aprovada.