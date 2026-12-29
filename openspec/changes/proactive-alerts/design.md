## Context (verificado no código)

- **Cron executa um turno de agente.** `internal/cron/runtime.go`. O acesso MCP é concedido **por servidor**: `CapabilityGrant.MCPServers` (`internal/cron/types.go:39-45`), resolvido por `resolveMCPGrant` (`internal/cron/mcp_config.go:41`). Se o agente pede o proxy `mcp` sem grant, a execução falha (`internal/cron/runtime.go:492-493`).
- **Execução silenciosa existe.** Sucesso com saída vazia vira `DeliveryStatusIgnored` e nenhum envio é tentado (`internal/cron/runtime.go:240-241`; `types.go:50-52`).
- **Intervalo.** O agendamento tem granularidade de minuto (`internal/cron/scheduler.go:255`). O poll padrão é de 1 minuto quando não configurado (`scheduler.go:42-43`); o daemon configura 15 s (`cmd/aurelia/app.go:462`). Não encontrei mínimo explícito de intervalo.
- **Custo.** Cada execução é um turno completo de modelo. Tokens e custo são gravados por execução (`internal/cron/types.go:68-87`: `CostUSD`, `InputTokens`, `OutputTokens`).
- **Duplicidade.** Não encontrei chave de deduplicação entre execuções de cron. O job guarda só o último status (`types.go:10-37`). Evitar repetição exigiria estado que o modelo lê. **Não verificado** se as execuções são isoladas sem histórico.
- **Proxy `mcp`.** Está em `EXTENSION_UTILITY_TOOLS` (`bridge/index.ts:1218-1223`). O perfil concede `mcpScript` (`internal/security/extension_tools.go:50`, `:61-70`). O prompt do cron exige `server` explícito (`internal/cron/runtime.go:539-546`). **Não encontrei filtro por ferramenta** no código da Aurelia: o grant é por servidor.
- **pi-mcp-adapter (PI CLI do Mac, `package.json` versão 7.0.1).** O `index.ts` exporta `registerMcpProtocol` e eventos de registro em runtime (`index.ts:2`, `:130-144`). **Não verificado:** a lista completa de exports e se existe chamada de ferramenta fora de sessão de agente.
- **Bridge.** `bridge/package.json:19-29` declara `@earendil-works/pi-ai`, `pi-coding-agent` e `pi-agent-core` (devDependency). Não há cliente MCP próprio: busca por `modelcontextprotocol` em `bridge/package.json` não retornou nada. Uma chamada direta exigiria dependência nova ou API do adaptador.
- **Servidor MCP no NAS.** **Não verificado.** Nenhuma máquina estava conectada ao serviço de ferramentas (`machine.list` vazio). Não li `.env.nas` (regra de segredos). Os nomes de servidores e ferramentas configurados ficam para a verificação de Igor.

## Comparação de caminhos

| Caminho | Como funciona | Ganha | Risco e gate |
|---|---|---|---|
| **a. Cron com modelo** | Job existente, aprovado; o modelo consulta a agenda pelo MCP e responde só se houver algo. | Zero código; aprende o que é útil. | Custo de um turno por execução; modelo lê texto não confiável **com ferramentas**; o grant não restringe ferramenta. **Gate:** negar ferramentas de escrita. |
| **b. Chamada determinística** | O daemon chama uma ferramenta de leitura fixa, sem modelo; regras, chave, outbox e texto fixos. | Barato, testável, sem modelo lendo texto. | Precisa de API de chamada fora de agente (adaptador ou dependência nova). **Gate:** verificar a API. |
| **c. Híbrido** | (a) como piloto para aprender quais avisos valem; (b) se provar valor. | Segue o motivo declarado por Igor e reduz o risco do início. | Depende dos dois gates. |

**Recomendação: c**, condicionada. O piloto (a) só começa se as ferramentas de escrita puderem ser negadas. Se não puderem, (a) não começa com esse servidor e o caminho passa a ser (b) direto, com a ferramenta de leitura numa allowlist no código.

### Ferramentas que a execução de (a) precisa ter negadas

- Enviar, responder ou criar rascunho de e-mail.
- Criar, alterar, mover ou cancelar eventos.
- Shell (`bash`) e qualquer edição de arquivo.
- Escrita de memória (`memory_write_page`, `memory_patch_page`, `memory_delete_page`, `memory_message_send`).
- Qualquer ferramenta MCP fora da lista de leitura.

O grant atual não nomeia ferramentas. Por isso a negação é um **gate**, não uma nota de rodapé: sem ela, (a) não começa.

### Texto não confiável

Assunto, descrição, local e corpo de e-mail são dados. Em (a) o modelo lê esse texto com ferramentas, então uma instrução injetada pode tentar acionar escrita. Em (b) nenhum modelo lê o texto.

## Fase 1 (b): desenho

- **Fonte:** `bridge/alerts_source.ts` (novo) chama uma ferramenta de leitura de uma allowlist fixa, pela API confirmada no gate.
- **Chave estável:** `fonte + calendário + UID + RECURRENCE-ID + início + tipo`.
- **Outbox:** tabela SQLite própria em `internal/alerts/outbox_store.go`. Não reaproveitar `pendingDeliveryStore`, que vive só em memória e expira em 15 min (`internal/telegram/delivery_store.go:9`, `:44`).
- **Pacote separado** (`internal/alerts/`). Motivo: cron executa turno de agente com grant e aprovação ligados à definição revisada (`internal/cron/approval_store.go:23`), e o registro de execução é por rodada (`types.go:68`). Um lembrete fixo não deve abrir um turno de agente. Reaproveitar: o padrão SQLite de `internal/cron/store.go:11`, a redação `internal/pipeline/redaction.go:101` e um sender estreito como `cron.ChatSender` (`internal/cron/delivery.go:10`).
- **Destinatário:** `alerts.chat_id` na configuração. Nunca vem do conteúdo do evento.
- **Logs:** só IDs e contagens; nenhum texto de evento.
- **Reinício:** linhas da outbox sobrevivem. Itens vencidos são descartados. A primeira sincronização é linha de base e não alerta.
- **Credencial revogada:** fonte vai para `paused` e um aviso é gravado com flag para sair uma vez.

## Critério de entrada da Fase 2 (determinístico)

Todas as condições precisam ser verdadeiras:

1. A Fase 1 foi validada live no NAS.
2. Durante 14 dias de piloto, Igor marcou cada aviso como útil ou não útil.
3. As regras fixas reproduzem **todo** aviso marcado como útil nos mesmos dados gravados, sem omissão.
4. Há no máximo um aviso não útil por dia, em média.
5. A outbox tem zero envios duplicados no período.

## Risks / Trade-offs

- Custo e tempo do piloto: medidos por execução, não estimados.
- Recorrência: a versão inicial usa as instâncias já expandidas pelo servidor MCP; implementar RRULE exigiria dependência e aprovação.
- Piloto com modelo pode gerar avisos repetidos: aceito durante os 14 dias, com anotação de Igor.