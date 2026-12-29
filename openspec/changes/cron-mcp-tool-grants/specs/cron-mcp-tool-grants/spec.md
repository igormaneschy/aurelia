## ADDED Requirements

### Requirement: Grant por ferramenta com servidor sem barra inalterado
O sistema SHALL aceitar o grant `<servidor>/<ferramenta>`. Um grant `<servidor>` sem barra MUST manter o significado atual e MUST NOT alterar o hash de nenhum job existente.

#### Scenario: grant de servidor inteiro
- **WHEN** um job existente tem grant só de servidor
- **THEN** o hash da definição é igual ao gravado antes da mudança

#### Scenario: grant por ferramenta
- **WHEN** o job é criado com `--mcp-server <server>/calendar_list_events`
- **THEN** a chamada de outra ferramenta do mesmo servidor é bloqueada

### Requirement: Chamada MCP de job de cron é allowlist exata
O bridge MUST permitir uma chamada `mcp` de job de cron somente quando `tool` for exatamente uma ferramenta concedida para o `server` informado, com chaves limitadas a `tool`, `server` e `args`. Toda outra forma MUST ser bloqueada.

#### Scenario: nome prefixado é bloqueado
- **WHEN** o job chama `<server>_calendar_list_events` com grant de `calendar_list_events`
- **THEN** a chamada é bloqueada pelo bridge

#### Scenario: nome de escrita é bloqueado
- **WHEN** o job chama `calendar_create_event` com grant só de leitura
- **THEN** a chamada é bloqueada e nenhuma chamada chega ao servidor

#### Scenario: forma não permitida é bloqueada
- **WHEN** a chamada usa `search`, `describe`, `connect`, `extract` ou um campo desconhecido
- **THEN** a chamada é bloqueada

### Requirement: Grants conflitantes ou inválidos são recusados
O sistema MUST recusar, na criação e na aprovação, servidor inteiro junto com ferramenta do mesmo servidor, curinga com ferramenta, ferramenta vazia, barra na ferramenta e servidor não configurado.

#### Scenario: servidor inteiro e ferramenta juntos
- **WHEN** o job pede `<server>` e `<server>/calendar_list_events`
- **THEN** a criação é recusada com mensagem clara

#### Scenario: servidor não configurado
- **WHEN** o job pede `desconhecido/calendar_list_events`
- **THEN** a criação é recusada

### Requirement: Cartão e prompt mostram as ferramentas permitidas
O cartão de revisão SHALL mostrar uma linha por ferramenta concedida. O prompt do job SHALL listar as ferramentas permitidas.

#### Scenario: cartão com grant por ferramenta
- **WHEN** o cartão é gerado para um job com duas ferramentas concedidas
- **THEN** o cartão tem duas linhas de ferramenta
