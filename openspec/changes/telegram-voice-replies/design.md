## Context

- Envio atual: `SendReplyWithContext` (`internal/telegram/output.go:265`) entrega só texto e devolve `pipeline.DeliveryResult` (`internal/pipeline/delivery.go:35`). A voz deve ser um passo **depois** do texto confirmado, com estado próprio.
- Pendências de entrega ficam só em memória (`internal/telegram/delivery_store.go:44`, TTL de 15 min em `:9`). Um áudio pendente não deve ser reenviado a partir daí.
- Redação existe em `internal/pipeline/redaction.go:101` (`RedactSecrets`); `redactAndTruncate` (`:21`) já aplica redação antes de cortar. O mesmo vale aqui.

## Goals / Non-Goals

- Goal: áudio pt-BR opt-in, com falha isolada do texto.
- Non-goal: decidir o provedor nesta fase; só existe uma interface.

## Decisions

1. **Interface dona.** `pkg/tts`: `Synthesizer.Synthesize(ctx, text) (audio []byte, err error)`. O adaptador OpenRouter é o único código que conhece HTTP. Timeout obrigatório no contexto (AGENTS.md, regra de contexto com timeout).
2. **Ordem.** Texto primeiro. O áudio é tentado depois, com timeout próprio. Erro vira log redigido e, no máximo, um aviso curto (*padrão*).
3. **Preparação do texto.** Markdown para texto falável: remove blocos de código, tabelas e URLs; redige segredos; só então aplica o limite de caracteres. Resposta acima do limite não gera áudio parcial (*padrão: sem áudio, com aviso*).
4. **Envio.** Tipo de voz do telebot (a confirmar na tarefa 1.3; não verificado nesta fase). Não usa `Bot.Raw`.
5. **Incerteza.** Se o envio de voz tiver resultado incerto, não há reenvio. A incerteza fica no log e não entra no `pendingDelivery` do texto.
6. **Chave.** Lida por `AppConfig.ProviderAPIKey` (`internal/config/config.go:296`), nunca logada nem incluída em erros.
7. **MP3.** Validação do cabeçalho (ID3 ou frame sync) e tamanho máximo antes de enviar.

## Risks / Trade-offs

- Custo e latência do provedor: não medidos. Limite diário de caracteres configurável.
- Qualidade pt-BR de cada modelo: não ouvida. Por isso a tarefa 1.1 é amostra para Igor escolher.
- Privacidade: o texto sai do NAS para mais um serviço. Documentado na proposta; opt-in limita a exposição.