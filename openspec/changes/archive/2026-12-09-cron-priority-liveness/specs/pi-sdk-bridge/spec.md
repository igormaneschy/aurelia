## ADDED Requirements

### Requirement: Lower-priority dispatch has a reserved slot

O slot tracker SHALL permitir que um pedido cron ou background adquira um slot
de dispatch enquanto existe trabalho interactive ativo, desde que nenhum outro
pedido cron/background esteja ativo. Um segundo pedido de prioridade inferior
SHALL esperar. Background SHALL continuar a ceder a cron.

#### Scenario: Cron while interactive is active

- **WHEN** existe um pedido interactive ativo e chega um pedido cron
- **THEN** o cron adquire o slot reservado e é despachado

#### Scenario: Background while interactive is active

- **WHEN** existe um pedido interactive ativo, nenhum cron/background ativo e
  chega um pedido background
- **THEN** o background adquire o slot reservado e é despachado

#### Scenario: Second lower-priority request waits

- **WHEN** o slot reservado está ocupado por cron ou background
- **THEN** outro pedido de prioridade inferior espera até o slot libertar

#### Scenario: Background yields to cron

- **WHEN** existe um pedido cron ativo e chega um pedido background
- **THEN** o background espera até o cron terminar
