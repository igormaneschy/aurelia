# cron-mcp-tool-grants Specification

## Purpose

Limitar um job de cron às ferramentas MCP concedidas uma a uma (`servidor/ferramenta`), com cada ferramenta listada no cartão de aprovação e no prompt do job.

## Requirements

### Requirement: Grant por ferramenta com servidor sem barra inalterado
O sistema SHALL aceitar o grant `server-a/<ferramenta>`. Um grant `server-a` sem barra MUST manter o significado atual e MUST NOT alterar o hash de nenhum job existente.

#### Scenario: grant de servidor inteiro
- **WHEN** um job existente tem grant só de servidor
- **THEN** o hash da definição é igual ao gravado antes da mudança

#### Scenario: grant por ferramenta
- **WHEN** o job é criado com `--mcp-server server-a/calendar_list_events`
- **THEN** a chamada de outra ferramenta do mesmo servidor é bloqueada

### Requirement: Chamada MCP de job de cron é allowlist exata
O bridge MUST permitir uma chamada `mcp` de job de cron somente quando `tool` for exatamente uma ferramenta concedida para o `server` informado, com chaves limitadas a `tool`, `server` e `args`. Toda outra forma MUST ser bloqueada.

#### Scenario: nome prefixado é bloqueado
- **WHEN** o job chama `server-a_calendar_list_events` com grant de `calendar_list_events`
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
- **WHEN** o job pede `server-a` e `server-a/calendar_list_events`
- **THEN** a criação é recusada com mensagem clara

#### Scenario: servidor não configurado
- **WHEN** o job pede `desconhecido/calendar_list_events`
- **THEN** a criação é recusada

### Requirement: Cartão e prompt mostram as ferramentas permitidas
O cartão de revisão SHALL mostrar uma linha por ferramenta concedida. O prompt do job SHALL listar as ferramentas permitidas.

#### Scenario: cartão com grant por ferramenta
- **WHEN** o cartão é gerado para um job com duas ferramentas concedidas
- **THEN** o cartão tem duas linhas de ferramenta

#### Scenario: toda superfície de aprovação mostra as ferramentas
- **WHEN** um job pendente com grant por ferramenta aparece na resposta de criação, no cartão de ativação enviado depois, no detalhe do menu com Ativar, na tela atualizada após toque em Ativar, na revisão privada ou em grupo
- **THEN** cada superfície mostra uma linha por ferramenta concedida, sem o hash de configuração MCP (só a revisão privada mostra o hash)

#### Scenario: cartão com servidor inteiro e grant por ferramenta
- **WHEN** o job tem um servidor inteiro e outro servidor com ferramentas listadas
- **THEN** o cartão mostra o servidor inteiro e as ferramentas, e diz que os servidores por ferramenta aceitam só as listadas

#### Scenario: lista longa retira Ativar sem cortar a lista
- **WHEN** a lista de ferramentas faz o cartão passar do limite de uma mensagem
- **THEN** o botão Ativar é omitido e nenhuma ferramenta é cortada do cartão
