## Why

Igor quer que o Aurelia avise sobre eventos próximos e e-mails relevantes sem ser perguntado. O servidor MCP de e-mail e agenda (Google) já está configurado e foi testado por ele. Por isso a change começa pelo menor passo: um piloto sem código e, depois, leitura determinística pelo mesmo acesso. Não há conector novo nem camada genérica de conectores.

**Origem:** pedido de Igor em 29/12/2026. Antecedente: o PRD de autonomia e as changes `personal-email-watch` e `personal-connectors` foram descartados em 09/12/2026 (`decisions/aurelia-autonomia-prd-descartado.md`, ai-memory). Nada deles é aprovado, retomado ou reaproveitado aqui; esta proposta começa do zero. **Motivo da rejeição, como declarado por Igor em 29/12/2026:** ele queria testar antes o uso de e-mail via MCP. O ai-memory não registra esse motivo; o registro acima é a declaração dele.

## What Changes

- **Fase 0, piloto (sem código):** um job de cron já existente, criado e aprovado por Igor, consulta a agenda pelo MCP e só responde quando há algo a dizer. Horário e duração são decisões abertas.
- **Fase 1 (detalhada):** leitura determinística. O daemon chama uma ferramenta de leitura permitida, **sem modelo**, aplica regras fixas, chave estável, outbox persistente e texto fixo.
- **Fase 2 (esboço):** e-mail por remetente ou etiqueta, com regras fixas.
- **Fase 3 (esboço):** resumo opcional por LLM, sem ferramentas.
- **Fase 4 (esboço):** push em vez de polling.
- Fases 2 a 4 exigem aprovação própria. O critério de entrada da Fase 2 está em `design.md`.

## Capabilities

### New Capabilities

- `proactive-alerts`: avisos fixos e determinísticos de agenda, com os requisitos da Fase 1.

## Impact

- Fase 0: nenhum código; um job de cron criado por Igor.
- Fase 1: `bridge/` (chamada de leitura), `internal/bridge` (cliente), `internal/alerts/` (novo), `internal/telegram` (adaptador fino de envio), `internal/config` (seção `alerts`), `cmd/aurelia/app.go` (wiring).
- Sem dependência nova prevista. Se o gate da Fase 1 exigir uma, ela precisa de aprovação.
- Tamanho: piloto **S**; Fase 1 **M**; change inteira **L**.

## Non-goals

- Conectores novos, OAuth novo ou credencial nova.
- Ações de escrita: enviar ou responder e-mail, criar, alterar ou cancelar eventos, shell, escrita de memória.
- Resumo por LLM e push na Fase 1.


## Decisões em aberto

| # | Decisão | Padrão recomendado |
|---|---|---|
| 1 | Horário do piloto | 07:00 diário, no fuso configurado |
| 2 | Duração do piloto | 14 dias |
| 3 | Quais calendários entram | Só o principal; Igor indica outros se quiser |
| 4 | Antecedência do lembrete | 15 minutos |
| 5 | Horário silencioso | 22:00 a 07:00 |
| 6 | Teto diário de avisos | 10 |
| 7 | Evento cancelado depois de avisado | Um aviso curto de cancelamento |
| 8 | Recorrência | Usar as instâncias já expandidas pelo MCP; sem RRULE nesta fase |
| 9 | Pacote separado ou cron | Pacote separado (`internal/alerts/`) |
| 10 | Critério para a Fase 2 | Como em `design.md` (cinco condições) |
| 11 | Piloto sem negação de ferramentas | Não começa; ver gate 0.2 |
| 12 | Dependência MCP no bridge | Nenhuma; usar a API do adaptador se confirmada no gate 1.1 |
| 13 | Filtro de e-mail na Fase 2 | Lista explícita de remetentes, decidida na Fase 2 |
| 14 | Provedor de resumo na Fase 3 | Nenhum até aprovação |
| 15 | Mecanismo de push na Fase 4 | Nenhum até aprovação |
| 16 | Destinatário | Chat privado do dono, pela configuração `alerts.chat_id` |
