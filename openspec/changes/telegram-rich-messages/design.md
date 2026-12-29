# Design — telegram-rich-messages (revisado em 2026-12-29)

## Fontes verificadas (2026-12-29)

- Bot API, https://core.telegram.org/bots/api, lida em 2026-12-29: "Rich Message Formatting Options", "Rich Message Limits", "Rich HTML style", `sendRichMessage` e `InputRichMessage`.
- Limites: texto de até 32768 caracteres UTF-8; até 500 blocos (itens de lista, linhas de tabela, citações e `details` contam); até 16 níveis; até 20 colunas; até 50 mídias.
- `sendRichMessage`: `chat_id`, `message_thread_id`, `rich_message` (obrigatório), `reply_parameters`, `reply_markup`, `disable_notification`, `protect_content`. Retorna a `Message`.
- `InputRichMessage`: exatamente um de `html`, `markdown` ou `blocks`; `skip_entity_detection` é opcional.
- Tags de `html` que usamos: h1 a h6, p, ul/ol/li, `input type="checkbox"`, table/tr/th/td (`bordered`, `align`), details/summary, blockquote, pre/code com `class="language-…"`, hr, b, i, s, code e a (só http e https).
- Não usados: `blocks`, `markdown`, mídia, `tg-button`, `tg-time`, `tg-emoji`, `tg-collage`.

## Contexto do código (verificado)

- Parser: goldmark v1.7.17 com `extension.GFM` (`internal/telegram/markdown.go`). Renderizador clássico: `telegramRenderer` em `markdown.go` e `markdown_renderer_*.go`.
- Envio: `sendTextWithSender` (`output.go:34`), `sendPartsWithContext` (`output.go:322`), `sendChunkWithRetries` (`output.go:388`), `floodRetryAfter` (`output.go:468`), `isFormattingRejected` (`output.go:490`), `isDefiniteTelegramFailure` (`output.go:516`).
- Recuperação: `resendPendingDelivery` (`delivery_recovery.go:67`) reenvia as partes pendentes a partir de `NextPart` com `sendPartsWithContext`. Resultado incerto só é reenviado depois de `/recuperar confirmar` (`delivery_recovery.go:33-40`).
- telebot v3.3.8: `Raw` (`api.go:22`) devolve o corpo e o erro de `extractOk` (`api.go:291`). `extractMessage` está em `api.go:342`.

## Decisões

1. **Parser e renderizador.** O parser é o goldmark com GFM que já existe. Um segundo `NodeRenderer` (`markdown_rich.go`) produz o HTML rico. A configuração comum fica em `newMarkdownWith` (`markdown.go`). Sem dependência nova.
2. **Segurança (vinculante).** O campo `markdown` nunca recebe texto do modelo. A saída só tem tags da allowlist; o resto é escapado como texto. HTML bruto é escapado, exceto os tokens exatos `<details>`, `<details open>`, `</details>`, `<summary>` e `</summary>`. Token desbalanceado recusa o rico. Links e autolinks só com http e https; imagens viram link http/https ou texto. Botões só via `reply_markup` montado pelo nosso código (não usado nesta entrega).
3. **Adaptador. Desvio do desenho original:** `sendRichMessage` não implementa `messageSender.Send`. O método recebe um objeto `rich_message`, que o `Send` do telebot não expressa. Usa `Bot.Raw("sendRichMessage", payload)` com `chat_id`, `message_thread_id` (quando maior que zero) e `rich_message{html, skip_entity_detection: true}`. Decodifica só `result.message_id`, o único campo que o pipeline guarda, e trata a ausência dele como erro.
4. **Fallback. Desvio do desenho original:** o fallback não usa `isFormattingRejected`. Os textos de erro do método novo são desconhecidos, e `isFormattingErrorText` cobre só erros de entidades do método clássico. A regra adotada é esta: um erro 4xx do Telegram (`isDefiniteTelegramFailure`) é recusa definitiva e nada foi enviado. O 400 entra nessa regra mesmo com texto desconhecido, porque o Telegram não cria a mensagem em resposta a uma requisição inválida. A recusa é registrada em log com o motivo (`description`), e o caminho clássico envia uma vez. Entram 404 (método inexistente) e 429 (o caminho clássico espera o limite).
5. **Incerteza.** Erro de rede, conexão caída, resposta ilegível ou resposta sem `message_id` é incerto. Nenhuma mensagem é reenviada. No chat, as partes clássicas ficam pendentes e só saem com `/recuperar confirmar` (`trySendRich` em `output.go`). No `/usage`, o erro sobe sem reenvio.
6. **Limites.** O renderizador recusa acima de 32768 caracteres, 500 blocos, 16 níveis ou 20 colunas, e o caminho clássico assume. A contagem de caracteres é conservadora: conta o HTML inteiro, tags incluídas.
7. **Quando usar o rico.** Recomendação: só quando o texto cabe em uma mensagem rica e tem algo que se ganha com ela (tabela, título, lista de tarefas, código longo). Motivos: clientes antigos, encaminhamentos e notificações mostram o HTML rico com menos ganho, e copiar texto rico perde a estrutura. **Nesta entrega, com a flag ligada, toda resposta do chat passa pelo rico.** A seleção por conteúdo é um ponto aberto para Igor.
8. **Respostas longas (não implementado).** A divisão em blocos com repetição de cabeçalho de tabela e de abertura de bloco de código não foi feita. `resendPendingDelivery` guarda só partes clássicas; partes mistas exigem guardar o tipo de cada parte.
9. **Superfícies.** Feito: respostas do chat (`SendReplyWithContext`) e `/usage` (tabela). Não feito: resultados de cron (`internal/cron/delivery.go` não foi avaliado em profundidade nesta entrega) e cards de aprovação e ativação, que ficam como estão.
10. **Edições, progresso e ids.** `Edit` clássico é mantido. O rico vale só para envio final. `OutboundMessageID` vem de `result.message_id`. `message_thread_id` vai explícito quando houver (gotcha `telegram-threadid-explicit`). O Rune não passa por este caminho e continua com Markdown simples.
11. **Flag.** `rich_messages` em `AppConfig`, com padrão desligado (valor zero). Com a flag desligada, o caminho e as requisições são os de hoje (teste `TestRichFlagOffSendsTodaysClassicRequest`).

## Riscos e compromissos

- Clientes antigos podem não mostrar o HTML rico. Não há detecção de cliente no servidor. Mitigação: flag desligada e validação com o cliente de Igor (Telegram e Rune).
- Uma recusa 4xx que chegue depois de o Telegram ter criado a mensagem não é possível pela documentação; se acontecer, o reenvio clássico duplicaria a resposta. A regra depende de a API responder 4xx apenas quando nada foi criado.
- A contagem de caracteres é conservadora; respostas no limite podem ser recusadas e cair no clássico, sem perda.