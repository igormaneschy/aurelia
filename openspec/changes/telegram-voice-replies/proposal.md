## Why

Igor decidiu que o Aurelia deve responder em voz, em português do Brasil (pt-BR). Hoje o áudio só existe na entrada: `handleVoice` baixa o áudio e transcreve com Groq (`internal/telegram/input.go:248`, `pkg/stt/groq.go:24`). Não há caminho de saída em áudio.

## What Changes

- Resposta em áudio **só por pedido**: comando `/voz` ou pedido explícito na mensagem. *Padrão sugerido, a confirmar.*
- O áudio **acompanha** o texto. O texto é enviado primeiro e continua sendo a resposta canônica.
- Falha de voz nunca bloqueia nem atrasa o texto, e não altera o estado de entrega do texto (`pipeline.DeliveryResult`).
- Interface própria de síntese em `pkg/tts/`, ao lado de `pkg/stt/`, com um adaptador OpenRouter. A listagem pública `https://openrouter.ai/api/v1/models?output_modalities=speech` (sem chave, consultada em 29/12/2026) lista os dois modelos, com 56 modelos de fala no total:
  - `microsoft/mai-voice-2.1-flash`: preço de entrada `0.000015`; vozes pt-BR `pt-BR-Caio`, `pt-BR-Grant`, `pt-BR-Harper`, `pt-BR-Luana`, `pt-BR-Pedro` e `pt-BR-Rafael`.
  - `hexgrad/kokoro-82m`: preço de entrada `0.00000099`; vozes `pf_dora`, `pm_alex` e `pm_santa`.
  - A listagem não diz a unidade do preço (caractere ou token) nem a qualidade das vozes. Esses pontos, e o endpoint `POST /api/v1/audio/speech`, **não verificados**. A escolha entre os modelos é a primeira tarefa.
- Texto sai redigido (segredos removidos antes de qualquer truncamento), sem código, tabelas nem URLs, com limites de caracteres, tempo e bytes.
- Validação do conteúdo MP3 antes do envio. Sem reenvio automático após entrega incerta.
- **Nota de privacidade:** o texto da resposta passa a ser enviado também a um provedor de síntese externo.

## Capabilities

### New Capabilities

- `telegram-voice-output`: resposta em áudio pt-BR opt-in, ao lado do texto.

## Impact

- `internal/telegram` (comando `/voz`, preparação do texto, envio de voz), `pkg/tts/` (novo), `internal/config` (opções e chave lida por `ProviderAPIKey`, `internal/config/config.go:296`), `cmd/aurelia/app.go` (wiring, como `buildTranscriber`, `cmd/aurelia/app.go:936`).
- Sem mudança em `internal/cron`, sem novo daemon, sem dependência nova prevista. Tamanho: **M**.

## Non-goals

- Conversa por voz (entrada e saída contínuas), chamadas, clonagem de voz.
- Áudio por padrão em toda resposta.
- Armazenar os áudios gerados.
- Player ou controle de voz no Rune.
- Alterar o STT existente.


## Decisões em aberto

| # | Decisão | Padrão recomendado |
|---|---|---|
| 1 | Provedor: `microsoft/mai-voice-2.1-flash` ou `hexgrad/kokoro-82m` | Escolher após as amostras (tarefa 1.1); os dois atrás da mesma interface |
| 2 | Quando falar | Só por pedido (`/voz` ou pedido explícito) |
| 3 | Limite de caracteres | Acima do limite, sem áudio e com aviso; valor inicial após medir custo |
| 4 | Falha de voz | Log redigido e um aviso curto |
| 5 | Voz padrão | A escolhida na amostra |
| 6 | Teto diário de caracteres | Definir após confirmar o preço |
