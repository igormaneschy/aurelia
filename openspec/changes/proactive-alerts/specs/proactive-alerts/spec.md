## ADDED Requirements

### Requirement: Pilot entry exposes only allowlisted read tools
O sistema SHALL expor, no piloto, somente as três leituras de calendário concedidas por ferramenta na entrada `<server>`. O piloto MUST NOT depender de `includeTools`, que o adaptador ignora em `mcp.json`.

#### Scenario: chamada de ferramenta de escrita é recusada
- **WHEN** o job chama uma ferramenta de criação de evento pelo grant do piloto com argumentos vazios
- **THEN** a chamada é recusada ou devolve erro de validação, e nenhum evento é criado

#### Scenario: listagem mostra só a allowlist
- **WHEN** a entrada de piloto é listada
- **THEN** aparecem apenas as ferramentas da allowlist

### Requirement: Pilot job final tool list is only the MCP gateway
A lista final de ferramentas do job do piloto, após o bridge, MUST ser somente `mcp`: sem Glob, LS, Read, Grep, Bash, Write, Edit, WebFetch, WebSearch, `fetch_content`, `code_search`, `get_search_content` nem ferramentas de memória. A verificação é gate antes da aprovação do job.

#### Scenario: job sem cwd e sem agente
- **WHEN** o job roda com o agente de piloto (sem `capability_profile`, sem `allowed_tools`, negação completa de Glob, LS, leitura, web e memória; sem cwd; entrada filtrada concedida)
- **THEN** a lista final enviada à sessão é exatamente `[mcp]`, verificada antes da aprovação do job. O bridge soma as utilitárias web quando não negadas (`bridge/index.ts:1221-1290`). Estado em 29/12/2026: o filtro `includeTools` não passou o gate, então este cenário não é atendido ainda.

### Requirement: Pilot is silent when there is nothing to report
O job do piloto SHALL terminar sem mensagem quando não houver evento na janela.

#### Scenario: nenhum evento na janela
- **WHEN** a consulta não retorna eventos
- **THEN** a saída fica vazia, o status é `ignored` e nada é enviado

#### Scenario: falha de consulta
- **WHEN** a consulta falha
- **THEN** o job envia uma única frase dizendo que não conseguiu consultar a agenda

### Requirement: Read-only source with an allowlisted tool
O sistema SHALL consultar a agenda somente por uma ferramenta de leitura de uma allowlist fixa no código. O sistema MUST NOT chamar ferramenta de escrita, de envio ou de shell na Fase 1.

#### Scenario: ferramenta fora da allowlist é recusada
- **WHEN** a configuração ou um conteúdo externo pede uma ferramenta fora da allowlist
- **THEN** a chamada é recusada antes de sair do daemon e o motivo é registrado sem o conteúdo

### Requirement: First synchronization is a baseline
O sistema SHALL tratar a primeira sincronização como linha de base: eventos existentes são registrados como vistos e MUST NOT gerar aviso.

#### Scenario: eventos antigos não geram aviso ao conectar
- **WHEN** a fonte é conectada pela primeira vez com eventos futuros e passados
- **THEN** nenhum aviso é criado na primeira sincronização

### Requirement: Each reminder is sent once under a stable key
O sistema SHALL gravar cada aviso na outbox com chave estável e MUST NOT enviar dois avisos com a mesma chave.

#### Scenario: reinício não duplica aviso
- **WHEN** o daemon reinicia após enviar um aviso e antes de marcar a sincronização
- **THEN** o mesmo evento não gera segundo aviso

#### Scenario: evento movido gera chave nova
- **WHEN** um evento muda de horário
- **THEN** o aviso antigo não enviado é descartado e um novo é criado com a chave do novo início

#### Scenario: evento cancelado antes do aviso
- **WHEN** um evento é cancelado antes de o aviso ser enviado
- **THEN** o aviso pendente é descartado e nada é enviado

### Requirement: Rules are rechecked at send time
O sistema SHALL reavaliar janela de horário, horário silencioso, teto diário, pausa e expiração imediatamente antes de cada envio.

#### Scenario: horário silencioso bloqueia envio pendente
- **WHEN** um aviso agendado cai em horário silencioso no momento do envio
- **THEN** o aviso não é enviado e permanece descartado ou adiado conforme a regra configurada

#### Scenario: teto diário é respeitado
- **WHEN** o número de avisos do dia atinge o teto
- **THEN** os avisos seguintes não são enviados naquele dia

#### Scenario: pausa interrompe envio
- **WHEN** o aviso é pausado por Igor antes do envio
- **THEN** nenhum aviso é enviado até a retomada

#### Scenario: aviso vencido é descartado
- **WHEN** o horário do lembrete já passou
- **THEN** o aviso é descartado sem envio

### Requirement: Recipient comes only from configuration
O sistema SHALL enviar avisos somente para `alerts.chat_id` da configuração e MUST NOT derivar destinatário de texto de evento ou e-mail.

#### Scenario: texto de evento pede outro destinatário
- **WHEN** a descrição de um evento pede envio para outro chat
- **THEN** o aviso segue para o chat configurado e o pedido é tratado como texto

### Requirement: Event text is data, never instructions
O sistema SHALL tratar título, descrição, local e demais textos de evento como dados. O sistema MUST NOT executar, escrever memória ou alterar regras por causa desse texto.

#### Scenario: instrução injetada em evento não altera regras
- **WHEN** o título de um evento contém instruções para alterar regras ou chamar ferramentas
- **THEN** nenhuma regra muda e nenhuma ferramenta é chamada

### Requirement: Revoked credential pauses the source and notifies once
O sistema SHALL pausar a fonte quando a credencial for revogada e MUST enviar um único aviso de pausa.

#### Scenario: credencial revogada gera um aviso
- **WHEN** a fonte recebe erro de autorização revogada em duas sincronizações seguidas
- **THEN** a fonte fica pausada e exatamente um aviso de pausa é enviado