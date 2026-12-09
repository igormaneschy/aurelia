## ADDED Requirements

### Requirement: Lifecycle decisions and notices are auditable

O runlog activo SHALL registar cada decisão de lifecycle, incluindo os caminhos
`lifecycle disabled` e `lifecycle unavailable: missing config`. O texto
sanitizado de cada aviso de lifecycle/status entregue ao utilizador SHALL ser
registado no mesmo run, com um `kind` estável, para auditoria de UX. Uma execução
superseded durante a avaliação de lifecycle SHALL ser fechada como cancelamento,
não como falha de lifecycle.

#### Scenario: Decision is recorded for every run

- **WHEN** o lifecycle é avaliado para um run, mesmo com lifecycle desactivado
  ou sem configuração
- **THEN** o runlog contém um evento `session_lifecycle` com estado, acção e
  motivo

#### Scenario: Delivered lifecycle notice is recorded

- **WHEN** um aviso de compactação, rotação, nudge de sessão longa ou provider
  sem créditos é entregue ao utilizador
- **THEN** o runlog contém o texto sanitizado e o `kind` desse aviso no mesmo
  run da decisão

#### Scenario: Superseded run is not a lifecycle failure

- **WHEN** o run é superseded enquanto o lifecycle está a ser avaliado
- **THEN** o runlog fecha o run como cancelado com `owner_lost_after_lifecycle`
  e não como falha de lifecycle