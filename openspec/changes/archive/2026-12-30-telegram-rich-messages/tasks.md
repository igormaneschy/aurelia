# Tarefas — telegram-rich-messages

Estado (2026-12-30): entregue na v0.75.0 (PR #159), com `rich_messages` desligado por padrão. Validação ao vivo parcial: ver a seção 4.6.

## 1. Gate de viabilidade
- [x] 1.1 Parâmetros, limites, tags, atributos e quebras de linha lidos na página oficial em 2026-12-29 (design, "Fontes verificadas").
- [x] 1.2 Teste com `httptest` e `telebot.NewBot(Offline)` para payload, thread e classificação 4xx.
- [ ] 1.3 Suporte mínimo de cliente: decisão do mantenedor pendente. Até lá a flag fica desligada.
- [x] 1.4 `resendPendingDelivery` lido (`delivery_recovery.go:67`): reenvia partes pendentes; incerto só com `/recuperar confirmar` (`:33-40`).

## 2. Renderizador e adaptador
- [x] 2.1 `markdown_rich.go` (allowlist, limites, `<br>`, pilha de details, títulos h3–h6, código, links http/https) e `markdown.go` (`newMarkdownWith`).
- [x] 2.2 `rich_send.go`: `sendRichMessage` sobre `Raw`; `sendRichReply` com redação, regra de conteúdo, fallback 4xx, espera do 429 e sanitização do erro.
- [x] 2.3 Incerteza sem reenvio: conexão caída, resposta ilegível e pânico em `Raw`.
- [x] 2.4 Amostras (clássico e rico) em `testdata/rich/`; `TestRichSamplesMatchGolden`.
- [x] 2.5 Quebras de linha com `<br>`; nenhum `\n` fora de `pre`/`code`.
- [x] 2.6 Regra de conteúdo (decisão 9).
- [x] 2.7 429: espera antes do envio clássico; cancelamento na espera não envia. Orçamento compartilhado documentado (decisão 24).
- [x] 2.8 Redação no ponto de entrada rico.
- [x] 2.9 Contexto cancelado não envia nada pelo rico.
- [x] 2.10 Pilha de `details`/`summary` (decisão 17), elementos vazios (decisão 19), NUL e UTF-8 (decisão 20), entidades (decisão 21).
- [x] 2.11 Títulos h3–h6 (decisão 15); amostras regeneradas: `comparison-table`, `step-list-code`, `long-collapsible`, `daily-agenda` (uma linha de título cada).

## 3. Integração
- [x] 3.1 `output.go` chama `trySendRich` (em `rich_send.go`) antes do caminho clássico.
- [x] 3.2 Incerteza no chat: partes clássicas pendentes, sem reenvio, só com `/recuperar confirmar`.
- [x] 3.3 `/usage` como tabela com envio rico. Sem entrada `/recuperar` (nota).
- [x] 3.4 `rich_messages` em `AppConfig`, padrão desligado.
- [x] 3.5 Resultados de cron em sucesso via `RichResultSender` (decisão 16). Falhas, aviso de aprovação e cards não mudaram.

## 4. Evidência
- [x] 4.1 Formato aceito pela API real do Telegram: as cinco amostras retornaram HTTP 200 (relatado pelo mantenedor, 2026-12-29).
- [x] 4.2 Revisão visual no celular pelo mantenedor: tabelas, lista de tarefas, seção recolhível (abre e fecha), títulos e código. Uma mudança pedida: títulos menores (tarefa 2.11).
- [x] 4.3 Integração do daemon com a flag ligada, no Telegram: chat, `/usage` e um resultado de cron. Itens não provados em 4.6.
- [x] 4.4 Cron ao vivo com resultado em tabela: um job agendado enviou o resultado como tabela.
- [ ] 4.5 Rune: fora desta mudança, não testado.

## 4.6 Validação ao vivo (v0.75.0, Telegram, flag ligada)
- [x] 4.6.1 Resposta de chat com tabela, títulos e listas.
- [x] 4.6.2 Blocos de código com linguagem.
- [x] 4.6.3 Lista de tarefas.
- [x] 4.6.4 `/usage` como tabela.
- [x] 4.6.5 Resposta curta em texto simples, que continua clássica.
- [x] 4.6.6 A API aceitou os envios, sem recusa no log.
- [ ] 4.6.7 Seção recolhível no chat: provada só por envio direto de amostra à API.
- [ ] 4.6.8 Recusa e fallback clássico.
- [ ] 4.6.9 Limite de taxa (429).
- [ ] 4.6.10 Envio incerto e `/recuperar`.
- [ ] 4.6.11 Entrega em grupo ou tópico.
- [ ] 4.6.12 Respostas longas.
- [ ] 4.6.13 Imagens com link.
- Nota: o log do daemon não registra quando uma mensagem sai como rica. A prova do caminho rico vem do resultado do envio e do próprio chat.

## 5. Validação local
- [x] 5.1 Build, vet, `-short`, race (telegram, config, cron), golangci-lint, openspec strict, `git diff --check` e bridge inalterado. Resultados no relatório da sessão.
- [x] 5.2 Mutações: itens 1, 2 e 6 revertidos um a um, com o teste que falha (relatório).

## Seguimentos
- [ ] S.1 Respostas longas em várias mensagens ricas (decisão em aberto).
- [ ] S.2 Confirmar se `br` e `hr` contam como bloco (design, em aberto).
- [ ] S.3 Orçamento único de espera para 429 (decisão 24).
- [ ] S.4 Aviso de aprovação e cards de aprovação e ativação com HTML rico (fora desta mudança).