## Why

Respostas longas, `/usage`, resultados de agendamentos e cards de fonte dependem hoje de HTML dividido em partes (`internal/telegram/output.go:36-38`, `internal/telegram/html_chunk.go:29`). A Bot API oficial documenta `sendRichMessage` e `sendRichMessageDraft`: verifiquei a existência dos dois nomes em https://core.telegram.org/bots/api (lido em 29/12/2026). Verificado na página oficial em 29/12/2026: `sendRichMessage` aceita `chat_id`, `message_thread_id`, `rich_message` (obrigatório), `reply_parameters`, `reply_markup`, `disable_notification` e `protect_content`, e devolve a `Message` enviada. `InputRichMessage` exige exatamente um de `html`, `markdown` ou `blocks`; mídia vai no campo `media`, referenciada por links `tg://`; `is_rtl` e `skip_entity_detection` são opcionais. Limite: **até 32768 caracteres UTF-8** no texto da mensagem rica. **Verificado depois (2026-12-29):** formato de `html` (tags, tabelas, detalhes, citações, código), limites e campos de `InputRichMessage`. **Não verificado:** suporte de clientes Telegram antigos (tarefa 1.3) e o rascunho (`sendRichMessageDraft`, fora desta mudança).

## What Changes

- **Gate de viabilidade antes de qualquer uso:** chamada do método pelo `Bot.Raw` do telebot. Verificado no código: `func (b *Bot) Raw(method string, payload interface{}) ([]byte, error)` (`gopkg.in/telebot.v3@v3.3.8/api.go:22`) aceita um método arbitrário. O JSON de retorno precisa passar por `extractOk` e `extractMessage` (`api.go:291`, `:342`) para virar `*telebot.Message`.
- Adaptador que implementa o mesmo contrato `Send` usado por `sendChunkWithRetries` (`internal/telegram/output.go:388`), para reaproveitar o rastreio de entrega.
- Fallback para o caminho HTML atual **somente** em rejeição de formato, sempre registrado em log com o motivo. Nunca reenvia conteúdo após resultado incerto.
- Drafts (`sendRichMessageDraft`, prévia de 30 segundos, finalizada com `sendRichMessage`) ficam **fora** desta change, em decisão própria.
- Cards: fonte com título e link; sem imagens.

## Capabilities

### New Capabilities

- `telegram-rich-output`: saída rica opcional com fallback registrado e sem duplicidade.

## Impact

- `internal/telegram` (adaptador, seleção de sender em `output.go`), `internal/cron/delivery.go` (resultado de agendamento via sender injetado), `internal/config` (flag `rich_messages`, padrão desligado). Sem dependência nova prevista. Tamanho: **M**.

## Non-goals

- Drafts; edição de mensagens; formatação nova no Rune; mudança no parser Markdown.


## Decisões em aberto

| # | Decisão | Padrão recomendado |
|---|---|---|
| 1 | Ativação | Flag `rich_messages` desligada até o gate passar |
| 2 | Superfícies primeiro | Feito: respostas do chat e `/usage`; respostas longas e cron ficam para depois |
| 3 | Fallback HTML | Só em recusa 4xx definitiva, com log do motivo (desvio em relação a `isFormattingRejected`) |
| 4 | Drafts (`sendRichMessageDraft`) | Fora desta change |
| 5 | Cards de fonte | Não aplicável: não há card de fonte no código; fora desta entrega |
| 6 | Suporte mínimo de cliente | Decidir na tarefa 1.3; sem decisão, flag desligada |

## Revisão de 2026-12-29

- Fatos verificados na Bot API (URL e data no design): limites, tags de `html`, campos de `InputRichMessage` e `sendRichMessage`.
- **Desvio 1:** o adaptador usa `Bot.Raw` e não implementa `messageSender.Send`. O método recebe um objeto `rich_message`, que `Send` não expressa.
- **Desvio 2:** o fallback vale para qualquer erro 4xx definitivo, não só para `isFormattingRejected`. Os textos de erro do método novo são desconhecidos.
- Feito: renderizador com allowlist, adaptador, fallback, incerteza sem reenvio, flag `rich_messages` desligada, respostas do chat e `/usage`.
- Não feito: resultados de cron, divisão de respostas longas, escolha de rico por conteúdo, validação viva.
- Ponto aberto para o mantenedor: suporte mínimo de clientes (tarefa 1.3).