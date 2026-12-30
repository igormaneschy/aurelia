# Design — telegram-rich-messages (revisado em 2026-12-29, rodada 3)

## Fontes verificadas (2026-12-29)

- Bot API, https://core.telegram.org/bots/api, lida em 2026-12-29: "Rich Message Formatting Options", "Rich Message Limits", "Rich HTML style", `sendRichMessage` e `InputRichMessage`.
- Limites: 32768 caracteres UTF-8; 500 blocos (a página lista blocos aninhados, itens de lista, itens ordenados, linhas de tabela, citações e blocos details); 16 níveis de formatação e blocos aninhados; 20 colunas; 50 mídias.
- Tags e atributos permitidos (são os únicos que o renderizador emite; o que a página lista e não está aqui não sai):
  - Bloco: `h3`, `h4`, `h5`, `h6` (sem atributos); `p`; `blockquote`; `ul`; `ol` (com `start="N"` quando N é diferente de 1); `li`; `pre` com `code` dentro (com `class="language-X"` só quando X casa `^[A-Za-z0-9+#.-]{1,32}$`); `table` com `bordered`; `tr`; `th` e `td` com `align="left"`, `"center"` ou `"right"`; `hr`; `details` (com `open` só se o modelo escrever `open`); `summary`.
  - Inline: `b`, `i`, `s`, `code`, `a` com `href` http ou https; `br`; `input type="checkbox"` (com `checked`), só como primeiro filho de `li`.
  - Não usados: `blocks`, `markdown`, mídia, `tg-*`, `img`, `aside`, `cite`, `blockquote expandable`.

## Evidência de formato ao vivo (relatada pelo mantenedor em 2026-12-29)

- As cinco amostras foram aceitas pela API real do Telegram: HTTP 200 em todas.
- o mantenedor revisou o resultado no celular: tabelas, lista de tarefas, seção recolhível (abre e fecha), títulos e código. Pediu uma mudança: títulos menores (decisão 15).
- Integração do daemon não testada ao vivo: a flag segue desligada e nenhuma requisição passou pelo daemon. Cron ao vivo e Rune continuam pendentes.

## Contexto do código (verificado)

- Renderizador: `internal/telegram/markdown_rich.go`. Adaptador, fallback, regra de conteúdo, redação e cancelamento: `internal/telegram/rich_send.go`.
- Chat: `SendReplyWithContext` (`output.go`) chama `trySendRich`.
- Cron: `internal/cron/delivery.go` define `RichResultSender`; `botChatSender.SendRichResult` (`bot.go`) é a única implementação.
- Erros: `sanitizeTelegramError` (`telegram_errors.go`).

## Decisões

1. **Parser.** O parser é o goldmark com GFM, compartilhado por `newMarkdownWith`. Um segundo `NodeRenderer` (`markdown_rich.go`) produz o HTML rico. Sem dependência nova.
2. **Segurança (vinculante).** Só tags da allowlist. HTML bruto é escapado, exceto `details` e `summary` no nível de bloco (decisão 17). Links e imagens só com http ou https. O campo `markdown` nunca recebe texto do modelo.
3. **Redação.** `sendRichReply` redige antes de renderizar. Todo caminho rico passa por ele (`TestRichPayloadIsRedacted`).
4. **Adaptador.** `Bot.Raw("sendRichMessage")` com `chat_id`, `message_thread_id` (quando maior que zero) e `rich_message{html, skip_entity_detection: true}`. Desvio: não implementa `messageSender.Send`, porque `Send` não expressa o objeto `rich_message`.
5. **Fallback.** Só erro 4xx definitivo, uma vez, com o motivo em log (`TestRichRefusalFallsBackOnceWithReason`).
6. **429.** Espera limitada a 60 s, antes do envio clássico. Cancelamento durante a espera não envia (`TestRichRateLimitWaitsBeforeClassic`, `TestRichRateLimitCancelledWaitLeavesClassicToReport`). Orçamento compartilhado: decisão 24.
7. **Incerteza.** Qualquer falha que não seja 4xx é incerta e não é reenviada. No chat, as partes clássicas ficam pendentes e saem só com `/recuperar confirmar` (`TestRichUncertainChatReplyStoresPendingAndResendsOnlyOnConfirm`). No cron não há `/recuperar` nem retry automático depois do dispatch (`docs/CRON_APPROVAL.md:134`): a incerteza vira falha de entrega, como o erro clássico de hoje.
8. **Contexto.** Contexto já cancelado: nada é enviado pelo rico, e o caminho clássico reage igual (`TestRichCancelledContextSendsNothing`). Cancelamento durante `Raw` não interrompe a requisição, porque `telebot.Raw` não recebe contexto; o resultado segue a resposta recebida.
9. **Regra de conteúdo.** Rico só com tabela, título, lista de tarefas, `details`, bloco de código cercado, ou quando o HTML clássico precisaria de mais de uma parte e o rico cabe. Caso contrário, a requisição é a de hoje. Decidido pelos contadores do renderizador (`richFeatures`), não por regex (`TestRichWorthSendingRule`, `TestRichPlainReplyKeepsClassicRequest`).
10. **Limites.** Acima de 32768 caracteres, 500 blocos, 16 níveis ou 20 colunas, o caminho clássico assume. A contagem de caracteres é conservadora: conta o HTML inteiro.
11. **Quebras de linha.** Quebra suave e forte viram `<br>`; `\n` em texto cru também. Nenhum `\n` sai fora de `pre` e `code`. Células de tabela não recebem `<br>`: GFM não tem quebra suave em célula, e a página lista cada célula como texto separado (`TestRichNewlinesOnlyInsidePre`, `TestRichSoftAndHardBreaksUseBR`, `TestRichListItemsHaveNoNewlineBeforeClose`, `TestRichRawBlockNewlinesBecomeBreaks`, `TestRichDetailsBlockHasNoStrayBreaks`).
12. **Superfícies.** Feito: respostas do chat, `/usage` (tabela) e resultados de cron em sucesso (decisão 16). Não feito: falhas de cron, aviso de aprovação, cards de aprovação e ativação, digests, edições e progresso.
13. **Edições, progresso e ids.** `Edit` clássico é mantido. `OutboundMessageID` vem de `message_id`. `message_thread_id` explícito quando houver (gotcha `telegram-threadid-explicit`). O Rune não passa por este caminho.
14. **Flag.** `rich_messages` em `AppConfig`, padrão desligado. Com a flag desligada as requisições são as de hoje (`TestRichFlagOffSendsTodaysClassicRequest`, `TestCronFlagOffIsTodaysRequest`).
15. **Títulos.** Markdown nível 1 e 2 vira `h3`; nível 3, `h4`; nível 4, `h5`; níveis 5 e 6, `h6`. Motivo: pedido do mantenedor depois de ver o resultado no celular. Testes: `TestRichHeadingLevelsMapToH3ToH6`, `TestRichHeadingsUseNumberedTags`. As amostras com títulos foram regeneradas (ver tarefas).
16. **Cron.** `internal/cron` define uma interface pequena, `RichResultSender`, sem importar telegram. `Deliver` usa o caminho rico só no sucesso (cabeçalho e saída juntos). Falhas continuam pelo `send` de hoje. `botChatSender.SendRichResult` decide: flag desligada chama `SendWithThread` (idêntico a hoje); flag ligada chama `sendRichOrClassic`, com a mesma regra de conteúdo, redação, fallback e incerteza. O cabeçalho `📋 Resultado agendamento (<id>):` não aciona o rico sozinho, porque é um parágrafo sem estrutura. Aviso de aprovação (`cron_notice_dispatch.go`), cards de aprovação e ativação (`cron_approval.go`, `cron_activation.go`), digests, fingerprints e agendamento não passam por este caminho e não mudaram. Testes: `TestCronResultPlainStaysClassic`, `TestCronResultTableIsOneRichMessageWithThread`, `TestCronFailureStaysClassicWithFlagOn`, `TestCronUncertainRichIsNotRepeated`, `TestCronRefusalFallsBackOnce`, `TestCronFlagOffIsTodaysRequest`, `TestDeliverSuccessUsesRichResultSender`, `TestDeliverFailureNeverUsesRichResultSender`.
17. **Details (uma pilha).** `details` e `summary` só no nível de bloco: inline recusa. `summary` só como primeiro filho do `details` aberto, uma vez, sem bloco antes nem dentro. `details` que abre ou fecha dentro de container Markdown (lista, citação, tabela, link, ênfase, título) recusa. Fechamento cruzado (inclusive `details` fechado com `summary` aberto) recusa. Não fechado recusa. Testes: `TestRichRefuses*`, `TestRichAcceptsWellFormedDetails`, `TestRichPropertyOutputIsWellFormed` (com pilha real de tags).
18. **Contagem.** `details` conta como bloco (a página lista blocos de details). `br` e `hr` contam, por conservadorismo: a página não os lista como blocos. Um bloco HTML cru conta 1 quando tem texto visível fora de `summary`. Texto cru inline não conta. Profundidade (16) conta listas, citações, tabelas, details, links, imagens e ênfase. Testes: `TestRichCountsDetailsAsBlock`, `TestRichDetailsLimitCountsEachSection`, `TestRichDepthCountsNestedDetails`, `TestRichCountsBreaksAsBlocks`, `TestRichCountsRuleAsBlock`.
19. **Elementos vazios.** Link sem texto mostra a URL escapada como texto, sem `<a>`: a URL é a única informação que sobra, e um link sem texto não tem alvo visível. Título, parágrafo, item de lista, citação, bloco de código (só com espaço) e lista sem itens são descartados, nunca enviados como tag vazia. Célula de tabela vazia é permitida, como em GFM. Testes: `TestRichLinkWithoutTextShowsURL`, `TestRichEmptyHeadingIsDropped`, `TestRichEmptyListItemIsDropped`, `TestRichEmptyCodeBlockIsDropped`.
20. **NUL e UTF-8 inválido.** Normalizados para U+FFFD só no caminho rico (`normalizeRichText`). Texto válido não muda (`TestRichNormalisesNULAndInvalidUTF8`, `TestRichKeepsValidTextUnchanged`). O caminho clássico não foi alterado: medido, ele passa `"a\x00b\xffc"` adiante sem mudança.
21. **Entidades.** O caminho clássico escapa o texto-fonte: `&copy;` aparece como o texto `&copy;`, e `&lt;b&gt;` como `&lt;b&gt;`. O rico faz o mesmo, escapado uma vez, e uma entidade decodificada nunca vira tag. Teste guarda: `TestRichEntitiesMatchClassicEscaping`.
22. **Erros de transporte.** O caminho rico passa o erro por `sanitizeTelegramError` antes de devolver. `errors.Is` continua valendo para as sentinelas (`TestRichTransportErrorIsRedacted`). Rastreamento: o erro rico volta por `sendRichReply` → `trySendRich` → `SendReplyWithContext` → `pipeline.go:1401` → `pipeline.go:1427`, que grava `sanitizeForPersistence(fmt.Sprint(err))` no log de execução. A redação desse último passo não foi verificada nesta rodada. O único log do caminho rico é a recusa 4xx, com a descrição do Telegram e sem URL. Caminho clássico, medido com token na URL do bot: o erro devolvido foi `EOF`, sem token e sem linha de log (`TestClassicTransportErrorIsRedacted`). Nenhuma correção no caminho clássico foi necessária para esse caso.
23. **Pânico em `Raw`.** `sendRichMessage` converte pânico em erro. A requisição pode ter chegado, então é incerta e não é reenviada (`TestRichPanicInRawIsUncertainNotResent`).
24. **429, orçamento.** A espera rica (até 60 s) acontece antes do envio clássico. O envio clássico mantém o próprio retry limitado (`deliveryMaxChunkAttempts` = 10, em `sendChunkWithRetries`). Pior caso: 60 s mais as esperas clássicas. Um orçamento único não foi implementado: exigiria descontar a espera rica das esperas clássicas, o que muda `sendChunkWithRetries`. Documentado, não corrigido.

## Riscos

- Clientes antigos podem não mostrar o HTML rico. Mitigação: flag desligada e validação com o cliente do mantenedor.
- Recusa 4xx que chegue depois de o Telegram ter criado a mensagem não é possível pela documentação; se acontecer, o reenvio clássico duplicaria a resposta.
- Cancelamento durante `Raw` não interrompe a requisição.

## Em aberto

- Respostas longas em várias mensagens ricas (exige tipo por parte em `pendingDelivery`).
- Confirmar se `br` e `hr` devem contar como bloco (a página não os lista).
- `/usage` não tem entrada `/recuperar` (nota documentada: a resposta de `/usage` não guarda partes pendentes).
- Tamanho de `output.go` (nota: não alterado nesta rodada).
- Validação viva do daemon, do cron e do Rune; suporte mínimo de clientes (tarefa 1.3).
- Aviso de aprovação e cards de aprovação e ativação com HTML rico (fora desta mudança).
- `segmentValue` fica: `text.Segment.Value` tem receptor ponteiro e `lines.At(i)` não é endereçável; o parâmetro por valor torna a chamada válida.

## Rodada 4: aberturas da revisão de 056de6f

25. **Âncoras aninhadas.** Dentro de um link ou de uma imagem, outro link, autolink ou imagem emite só o texto; sem texto, emite a URL escapada. Nenhum `a` sai dentro de outro `a`. Testes: `TestRichLinkedImageHasNoNestedAnchor` (vermelho antes da correção), `TestRichAutoLinkInsideLinkShowsTextOnly` (vermelho), `TestRichEmptyImageInsideLinkShowsURLText` (já passava: a URL sai como texto sem `<a>` interno, guarda). O oráculo `richWellFormed` recusa `a` aninhado e o gerador inclui imagens e autolinks dentro de links. Mutação: remover `r.anchors == 0` da abertura do `<a>` faz `TestRichLinkedImageHasNoNestedAnchor` e `TestRichPropertyOutputIsWellFormed` falharem; restaurado byte a byte.
26. **details sem summary.** `details` sem `summary` é recusado e o envio segue o caminho clássico, porque a página só mostra `details` com `summary`. Teste: `TestRichRefusesDetailsWithoutSummary` (vermelho antes da correção: `<details><p>texto</p></details>` era aceito).
27. **Cron: 429 e incerteza.** O envio rico de resultado de cron espera no máximo 60 s em 429, e essa espera não pode ser cancelada: `SendRichResult` não recebe contexto e `sendRichOrClassic` usa `context.Background()` (`rich_send.go:125`). No chat, a espera respeita o contexto da resposta. Resultado incerto de cron é registrado como falha de entrega: `Deliver` devolve erro, nada é reenviado e não há entrada em `/recuperar`, porque o cron não tem essa fila. O chat, ao contrário, mantém `/recuperar confirmar` (decisão 7).

## Notas de renderização (2026-12-30)

Fatos verificados no Telegram com as amostras reais (HTTP 200, vistas no app):
- `<br><br>` dentro de um mesmo `<p>` mostra exatamente uma linha em branco.
- `<br>` solto entre blocos vira um parágrafo próprio cujo texto é "\n" e mostra cerca de uma linha e meia em branco.

Regras que seguem (código: `markdown_rich.go`, `paragraphGap`):
- Parágrafo seguido de parágrafo: um `<p>` com `<br><br>` entre os textos. Não conta bloco.
- Parágrafo antes de lista: sem separador, para a frase que introduz a lista ficar junto dela.
- Lista seguida de parágrafo: um `<br>` solto. Conta 1 bloco.
- `<br>` dentro de parágrafo (quebra de linha) não conta bloco. Isto substitui a contagem conservadora da decisão 18 para quebras de linha.
- Limite local: 167 ciclos parágrafo+lista somam 500 blocos e são aceitos; 168 somam 503 e são recusados antes do envio (`TestRichSeparatorsCountTowardLocalLimit`).
- Mesma regra dentro de citações e de `details`.

Pendente: o espaçamento de `<br>` solto entre blocos ainda não foi conferido no celular com esta versão.

## Notas de 2026-12-30 (revisão do guia de tabelas)

- A API manteve `<br>` dentro de um mesmo parágrafo como quebras de linha do próprio bloco, sem criar blocos.
- Separadores soltos dentro de `details` viraram parágrafos próprios, como no nível superior.
- Citações e itens de lista não foram verificados ao vivo.
- O guia de tabelas segue o bloco de contexto do Telegram (ramo padrão de `buildSurfaceInstructions`). Pedidos do Rune chegam por `handleTUISend` (`cmd/aurelia/tui_handler.go:252`, despachado em `:53`) e usam o pipeline TUI, que não recebe o guia.
