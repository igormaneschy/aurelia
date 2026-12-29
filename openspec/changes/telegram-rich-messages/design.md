# Design — telegram-rich-messages (revisado em 2026-12-29, rodada 2)

## Fontes verificadas (2026-12-29)

- Bot API, https://core.telegram.org/bots/api, lida em 2026-12-29: "Rich Message Formatting Options", "Rich Message Limits", "Rich HTML style", `sendRichMessage` e `InputRichMessage`.
- Limites: texto de até 32768 caracteres UTF-8; até 500 blocos, incluindo blocos aninhados, itens de lista, linhas de tabela, citações e blocos `details` (lista literal da página); até 16 níveis; até 20 colunas; até 50 mídias.
- Quebra de linha: a página diz que, no estilo HTML, o texto com quebras de linha no código-fonte aparece "na mesma linha". Os exemplos usam `<br>` dentro de citações. Por isso o renderizador emite `<br>` para quebras suaves e fortes e nunca emite `\n` fora de `pre`/`code`.
- Células de tabela: a página lista cada célula como um texto separado. Não há quebra suave dentro de uma célula em Markdown GFM, então nenhuma célula recebe `<br>`.
- `<br>` e `<hr>` não aparecem na lista de blocos contados. `<hr>` continua contando como bloco, porque o código já o contava (decisão conservadora). Confirmação pendente: ver pontos em aberto.
- `sendRichMessage`: `chat_id`, `message_thread_id`, `rich_message` (obrigatório), `reply_parameters`, `reply_markup`, `disable_notification`, `protect_content`. Retorna a `Message`.
- `InputRichMessage`: exatamente um de `html`, `markdown` ou `blocks`; `skip_entity_detection` é opcional.

## Contexto do código (verificado)

- Parser: goldmark com `extension.GFM` (`internal/telegram/markdown.go`), compartilhado por `newMarkdownWith`. Renderizador rico: `internal/telegram/markdown_rich.go`.
- Adaptador, fallback, regra de conteúdo e cancelamento: `internal/telegram/rich_send.go`.
- Chamada no fluxo de resposta: `SendReplyWithContext` em `internal/telegram/output.go`, que chama `trySendRich` (definido em `rich_send.go`) antes de `sendReplyPartsWithContext`.
- Envio clássico: `sendChunkWithRetries` (`output.go`), `floodRetryAfter`, `isDefiniteTelegramFailure`, `waitForDeliveryDelay` (`output.go:244`).
- Recuperação: `resendPendingDelivery` (`delivery_recovery.go:67`); `cmdRecoverDelivery` (`delivery_recovery.go:22`) reenvia partes incertas só com `/recuperar confirmar`.
- telebot v3.3.8: `Raw` devolve o corpo e o erro de `extractOk`. `Raw` não aceita contexto: um cancelamento durante a requisição não a interrompe.

## Decisões

1. **Parser e renderizador.** O parser é o goldmark com GFM já existente. Um segundo `NodeRenderer` (`markdown_rich.go`) produz o HTML rico. Sem dependência nova.
2. **Segurança (vinculante).** O campo `html` recebe só tags da allowlist. Todo o resto é escapado como texto. HTML bruto é escapado, exceto os tokens exatos `<details>`, `<details open>`, `</details>`, `<summary>` e `</summary>`. Token desbalanceado recusa o rico. Links só com `http` e `https`; imagens viram link `http`/`https` ou texto. O campo `markdown` nunca recebe texto do modelo. Botões só via `reply_markup` montado pelo nosso código (não usado nesta entrega).
3. **Redação.** `sendRichReply` (`rich_send.go`) é a única entrada rica. Ela chama `redact.BotTokens` antes do renderizador. Assim nenhum chamador rico consegue pular a redação. Teste: `TestRichPayloadIsRedacted`.
4. **Adaptador. Desvio do desenho original:** `sendRichMessage` não implementa `messageSender.Send`, porque `Send` não expressa o objeto `rich_message`. Usa `Bot.Raw("sendRichMessage", payload)` com `chat_id`, `message_thread_id` (quando maior que zero) e `rich_message{html, skip_entity_detection: true}`. Sucesso sem corpo legível ou sem `message_id` é erro (incerto).
5. **Fallback. Desvio do desenho original:** o fallback não usa `isFormattingRejected`. A regra é: erro 4xx definitivo (`isDefiniteTelegramFailure`) é recusa, nada foi criado, e o caminho clássico envia uma vez, com o motivo em log. O 404 cobre método inexistente.
6. **429.** Um 429 não cria mensagem. A espera do `retry_after` (limitada a 60 s) roda antes do envio clássico, com `waitForDeliveryDelay`. Cancelamento durante a espera devolve "não enviado" e deixa o caminho clássico informar o cancelamento. Teste: `TestRichRateLimitWaitsBeforeClassic`.
7. **Contexto.** Contexto já cancelado: nada é enviado pelo rico, e o caminho clássico reage da mesma forma. Cancelamento durante `Raw` não interrompe a requisição HTTP. Se a requisição devolver sucesso, a entrega é tratada como enviada; se devolver erro, vale a regra de incerteza ou de recusa. Teste: `TestRichCancelledContextSendsNothing`.
8. **Incerteza.** Erro de rede, conexão caída, resposta ilegível ou sem `message_id` é incerto. Nenhuma mensagem é reenviada. No chat, as partes clássicas ficam pendentes e só saem com `/recuperar confirmar`. Teste: `TestRichUncertainChatReplyStoresPendingAndResendsOnlyOnConfirm`.
9. **Regra de conteúdo (decisão de Igor).** Com a flag ligada, o rico é usado só quando:
   - a resposta tem tabela, título, lista de tarefas, seção `details` ou bloco de código cercado (`fenced`), ou
   - o HTML clássico precisaria de mais de uma parte e o rico cabe em uma mensagem.
   Caso contrário, a requisição é a mesma de hoje (`sendMessage`). Decisão tomada pelos contadores do renderizador (`richFeatures`), não por regex sobre o texto. Testes: `TestRichWorthSendingRule`, `TestRichTriggersUseOneRichMessage`, `TestRichPlainReplyKeepsClassicRequest`.
10. **Limites.** O renderizador recusa acima de 32768 caracteres, 500 blocos, 16 níveis ou 20 colunas, e o caminho clássico assume. A contagem de caracteres é conservadora: conta o HTML inteiro, tags incluídas.
11. **Quebras de linha.** Quebra suave e forte viram `<br>`. Nenhum `\n` do renderizador fica fora de `pre`/`code`. Texto cru em bloco HTML: quebras viram `<br>`; espaço em branco que só separa tags é descartado. Testes: `TestRichSoftAndHardBreaksUseBR`, `TestRichListItemsHaveNoNewlineBeforeClose`, `TestRichNewlinesOnlyInsidePre`, `TestRichRawBlockNewlinesBecomeBreaks`, `TestRichDetailsBlockHasNoStrayBreaks`.
12. **Superfícies.** Feito: respostas do chat (`SendReplyWithContext`, com `trySendRich`) e `/usage` (tabela, `sendRichOrClassic`). Não feito: resultados de cron, cards de aprovação e ativação, respostas longas divididas em várias mensagens ricas.
13. **Edições, progresso e ids.** `Edit` clássico é mantido. `OutboundMessageID` vem de `result.message_id`. `message_thread_id` vai explícito quando houver (gotcha `telegram-threadid-explicit`). O Rune não passa por este caminho.
14. **Flag.** `rich_messages` em `AppConfig`, padrão desligado. Com a flag desligada, as requisições são as de hoje (`TestRichFlagOffSendsTodaysClassicRequest`).

## Riscos e compromissos

- Clientes antigos podem não mostrar o HTML rico. Não há detecção de cliente no servidor. Mitigação: flag desligada e validação com o cliente de Igor (Telegram e Rune).
- Uma recusa 4xx que chegue depois de o Telegram ter criado a mensagem não é possível pela documentação; se acontecer, o reenvio clássico duplicaria a resposta.
- Cancelamento durante `Raw` não interrompe a requisição. O resultado segue a resposta recebida.

## Em aberto (follow-ups)

- Respostas longas divididas em várias mensagens ricas (exige tipo por parte em `pendingDelivery`).
- Resultados de cron (`internal/cron/delivery.go`) e cards de aprovação e ativação. Ver resposta de leitura na sessão.
- Confirmar se `<hr>` conta como bloco (a página não o lista).
- Suporte mínimo de clientes (tarefa 1.3).
- Validação viva com a flag ligada, depois do deploy.