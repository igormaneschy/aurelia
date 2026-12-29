# pipeline-chat-scope-isolation Specification

## Purpose

Garantir que o escopo de um pedido de chat não altere a lista de ferramentas do perfil compartilhado, nem em capacidade livre do slice, nem sob requisições concorrentes.

## Requirements

### Requirement: Chat scope MUST NOT write into the profile's tool list backing array

Ao montar o escopo de um chat sem diretório de trabalho, o sistema MUST NOT gravar nenhum elemento do array de apoio de `pp.DisallowedTools`, inclusive posições além do comprimento e dentro da capacidade.

#### Scenario: Chat-mode denials keep the profile list unchanged

- **WHEN** `pp.DisallowedTools` tem capacidade livre e o chat não tem diretório de trabalho
- **THEN** o comprimento do slice do perfil e todos os elementos dentro da capacidade permanecem como estavam antes da chamada

#### Scenario: Concurrent chat scopes on one profile

- **WHEN** duas montagens de escopo para o mesmo perfil rodam em paralelo sob o detector de corrida
- **THEN** nenhuma corrida é reportada e cada resultado contém as negações do modo chat

### Requirement: Reproduction MUST precede any production change

A correção de produção MUST só ser feita se o teste de aliasing falhar no código atual, e MUST ser registrada como não reproduzida caso contrário.

#### Scenario: Aliasing not reproduced

- **WHEN** o teste de aliasing passa no código atual
- **THEN** nenhuma linha de produção muda, o teste permanece como caracterização e o achado AUD-06 é registrado como não reproduzido
