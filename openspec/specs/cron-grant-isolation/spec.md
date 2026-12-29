# cron-grant-isolation Specification

## Purpose

Garantir que a concessão de um job de cron não grave nas listas de ferramentas do agente, nem em capacidade livre, nem na lista de um job concorrente ou sequencial.

## Requirements

### Requirement: Cron grants MUST NOT write into agent tool lists

Trata-se de endurecimento: nenhuma corrupção de produção foi observada (ver design.md, trilha cron).

Ao aplicar a concessão de um job, o sistema MUST NOT gravar em nenhum elemento, inclusive além do comprimento, das listas `AllowedTools` ou `DisallowedTools` recebidas do agente. A remoção de nomes e a adição de nomes MUST devolver listas novas, preservando nil e lista vazia não nula.

#### Scenario: Spare capacity in an agent deny-list

- **WHEN** a lista de negações do agente tem capacidade livre e um job aplica sua concessão
- **THEN** nenhum elemento além do comprimento original é escrito

#### Scenario: Sequential jobs on one agent

- **WHEN** dois jobs com concessões diferentes rodam em sequência sobre o mesmo agente
- **THEN** a negação de `mcp` do primeiro job permanece em sua lista

#### Scenario: Agent allow-list after a removal

- **WHEN** um job remove um nome da lista de permissões que recebeu do agente
- **THEN** a lista de permissões do agente permanece igual à original

#### Scenario: Nil and empty lists

- **WHEN** a remoção ou a adição recebe nil ou lista vazia
- **THEN** nil continua nil, e lista vazia não nula continua não nula

### Requirement: Cron dispatch MUST NOT send an empty tool allowlist

A preparação de um job MUST falhar quando a lista de ferramentas concedida ao pedido estiver vazia depois da concessão.

#### Scenario: Observe agent with no granted tool

- **WHEN** um agente observe declara `Bash` em `AllowedTools`, com cwd e sem concessão MCP
- **THEN** a preparação do pedido retorna erro e nenhum pedido é enviado ao bridge

### Requirement: Cron jobs without WebFetch MUST deny the web utility tools

Quando a lista final de ferramentas de um job não contém `WebFetch`, a concessão MUST negar `code_search`, `fetch_content` e `get_search_content`, sem duplicatas. A lista de nomes MUST vir de uma única fonte, e um teste MUST falhar se o bridge definir uma ferramenta utilitária nova que não seja web (exceto `mcp`).

#### Scenario: Job without WebFetch

- **WHEN** um job sem agente, sem diretório e com um grant MCP é preparado
- **THEN** a lista de negações contém cada nome web exatamente uma vez e a lista concedida não contém `WebFetch`

#### Scenario: Job that keeps WebFetch

- **WHEN** um job execute_safe com `WebFetch` concedido é preparado
- **THEN** nenhum nome web é negado por esta regra

#### Scenario: Fingerprint of an unchanged request

- **WHEN** uma requisição cujas listas não recebem negação web é convertida em fingerprint
- **THEN** o valor é o mesmo de antes desta mudança (golden `26e2e16e…`)
