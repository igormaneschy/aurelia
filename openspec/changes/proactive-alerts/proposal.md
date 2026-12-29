## Why

Igor quer que o Aurelia avise sobre eventos próximos e e-mails relevantes sem ser perguntado. O servidor MCP de e-mail e agenda já está configurado e foi testado por ele. A change começa pelo menor passo: um piloto de agenda que usa o **servidor já configurado**, com grant por ferramenta (change `cron-mcp-tool-grants`), limitado a três leituras de calendário. Depois, uma leitura determinística pela mesma entrada.

**Origem:** pedido de Igor em 29/12/2026. Antecedente: o PRD de autonomia e as changes `personal-email-watch` e `personal-connectors` foram descartados em 09/12/2026 (`decisions/aurelia-autonomia-prd-descartado.md`, ai-memory). Nada deles é aprovado, retomado ou reaproveitado. Motivo da rejeição, declarado por Igor em 29/12/2026: queria testar antes o uso de e-mail via MCP.

## What Changes

- **Fase 0, piloto (depende de `cron-mcp-tool-grants`, depois de v0.73.5):** grant por ferramenta sobre a entrada MCP existente `<server>` (sem entrada nova no `mcp.json`, sem arquivo de agente), e um job de cron criado por `/cron add` com as três leituras. O job responde apenas quando há algo a dizer; caso contrário fica em silêncio.
- **Fase 1:** leitura determinística pela mesma entrada, sem modelo: regras fixas, chave estável, outbox persistente, texto fixo.
- **Fase 2 (esboço):** e-mail por remetente ou etiqueta, com outra entrada filtrada de leitura de e-mail.
- **Fase 3 (esboço):** resumo opcional por LLM, sem ferramentas.
- **Fase 4 (esboço):** push em vez de polling.

Fases 2 a 4 exigem aprovação própria. O critério de entrada da Fase 2 está em `design.md`.

## Capabilities

### New Capabilities

- `proactive-alerts`: piloto de agenda e avisos fixos e determinísticos (Fase 1).

## Impact

- Fase 0: nenhuma alteração no `mcp.json`. Depende de `cron-mcp-tool-grants` (código, depois de v0.73.5) e da criação do job pelo Igor. Nenhum código de alertas.
- Fase 1: `bridge/` (chamada de leitura), `internal/bridge` (cliente), `internal/alerts/` (novo), `internal/telegram` (adaptador fino), `internal/config` (seção `alerts`), `cmd/aurelia/app.go`.
- Sem dependência nova prevista; se o gate 1.2 exigir uma, precisa de aprovação.
- Tamanho: piloto **S**; Fase 1 **M**; change inteira **L**.

## Non-goals

- Conectores novos, OAuth novo, credencial nova.
- Qualquer escrita: enviar ou responder e-mail, criar, alterar ou apagar eventos, arquivos ou memória.
- Shell, navegação web, busca e leitura de memória no job do piloto (a lista final deve ser só `mcp`).
- Resumo por LLM e push na Fase 1.

## Decisões do piloto

Decididas por Igor em 29/12/2026 (aprovação do piloto e da entrada filtrada no NAS, sem criar nem aprovar job):

| # | Decisão | Valor |
|---|---|---|
| 1 | Ferramentas de leitura do piloto | `<server>/calendar_list_calendars`, `<server>/calendar_list_events` e `<server>/calendar_get_event`; nenhuma outra |
| 2 | Calendários | Só o principal |
| 3 | Horário e duração | Uma execução por dia, às 07:00 no horário dele, por 7 dias |
| 4 | Avisos repetidos durante o piloto | Aceitos; Igor anota cada repetição |
| 5 | Ferramentas nativas do job | Só `mcp`: utilitárias web, memória, `find` e `ls` negados (recomendação; pergunta 1 em `cron-mcp-tool-grants/design.md`) |

Decisões 4 e 5 entram com o padrão recomendado; Igor confirma antes de o job ser criado.