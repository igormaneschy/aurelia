# bridge-empty-tool-allowlist Specification

## Purpose

Impedir que uma requisição com contexto de segurança habilitado e sem ferramenta concedida receba as ferramentas padrão do SDK.

## Requirements

### Requirement: An enabled security context with no granted tool MUST get an empty tool list

O bridge MUST enviar ao SDK uma lista vazia de ferramentas quando a requisição tem contexto de segurança habilitado e nenhuma ferramenta concedida. Nessa lista não entram built-ins, ferramentas utilitárias de extensão nem `mcp`. Uma requisição sem contexto de segurança MUST manter o comportamento atual.

#### Scenario: Observe chat

- **WHEN** um turno de chat com perfil observe e sem diretório é enviado
- **THEN** a sessão não recebe ferramenta alguma, nem Bash, Write, WebFetch nem `mcp`

#### Scenario: Ordinary chat keeps its tools

- **WHEN** um turno de chat sem perfil, com ou sem diretório, é enviado
- **THEN** a lista de ferramentas não é vazia e a sessão mantém o proxy `mcp`

#### Scenario: Deny-only request with an enabled security context

- **WHEN** a requisição traz denylist e nenhuma allowlist, com contexto de segurança habilitado
- **THEN** a lista enviada ao SDK é vazia

#### Scenario: Request without a security context

- **WHEN** a requisição não traz contexto de segurança
- **THEN** a lista enviada ao SDK é a mesma de antes desta mudança
