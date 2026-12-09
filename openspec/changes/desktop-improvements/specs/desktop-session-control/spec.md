## Purpose

Permite que cada sessão local execute de forma independente, que o utilizador
cancele apenas a execução alvo e que um run continue no daemon quando o cliente
se desliga, podendo ser reatado ao reabrir.

## ADDED Requirements

### Requirement: Executions are isolated per session

O daemon SHALL permitir no máximo uma execução activa por sessão local e SHALL
permitir execuções simultâneas em sessões diferentes. Um pedido numa sessão com
execução activa SHALL ser rejeitado com erro claro, sem afectar as outras
sessões.

#### Scenario: Two sessions run concurrently

- **WHEN** duas sessões locais enviam um pedido antes de a outra terminar
- **THEN** ambas progridem, cada uma com o seu estado de execução

#### Scenario: Duplicate request on the same session is rejected

- **WHEN** uma sessão com execução activa envia um segundo pedido
- **THEN** o segundo pedido é rejeitado com uma mensagem que identifica a sessão
- **AND** a execução original continua

#### Scenario: Cancel is scoped to the session

- **WHEN** o utilizador cancela a execução de uma sessão
- **THEN** as execuções das outras sessões continuam

### Requirement: Cancellation is explicit and scoped

O Desktop SHALL enviar um pedido de cancelamento que identifica a sessão. O
daemon SHALL terminar apenas a execução dessa sessão, parar o stream e emitir um
evento terminal de cancelamento. Cancelar uma sessão sem execução SHALL ser um
no-op bem-sucedido.

#### Scenario: Cancel an active run

- **WHEN** o utilizador cancela uma sessão com execução activa
- **THEN** o daemon termina essa execução e emite o evento terminal de cancelamento
- **AND** o Desktop mostra a resposta como cancelada

#### Scenario: Cancel an idle session

- **WHEN** o utilizador cancela uma sessão sem execução activa
- **THEN** a operação devolve sucesso sem alterar outras sessões

### Requirement: Runs survive client disconnection

Quando a conexão IPC cai ou o cliente fecha, o daemon SHALL continuar a execução
até ao fim, salvo cancelamento explícito. Os eventos SHALL ser bufferizados por
run com um limite definido e o cliente SHALL poder reatar a um run activo ou
recente, recebendo o output em falta sem duplicar mensagens já entregues.

#### Scenario: Disconnect and reattach mid-run

- **WHEN** o cliente se desliga a meio de uma execução e volta a ligar-se antes do fim
- **THEN** o daemon continua a execução
- **AND** o cliente reata e recebe o output desde o último evento entregue

#### Scenario: Reopen after completion

- **WHEN** o cliente fecha durante uma execução e reabre depois de ela terminar
- **THEN** o Desktop mostra o resultado completo e o desfecho do run
- **AND** não inicia uma nova execução automaticamente

#### Scenario: Slow client does not grow memory without bound

- **WHEN** o cliente não consome eventos e o buffer atinge o limite
- **THEN** o daemon descarta eventos antigos de forma controlada e mantém o run
- **AND** regista a perda de eventos para o cliente

### Requirement: Run state is discoverable and bounded

O daemon SHALL expor por sessão o estado dos runs activos e recentes (activo,
concluído, cancelado ou falhado), com retenção limitada. O Desktop SHALL mostrar
esse estado e permitir reatar a runs activos ou recentes.

#### Scenario: List the active run of a session

- **WHEN** o Desktop abre uma sessão com uma execução em background
- **THEN** a sessão indica que existe um run activo e permite reatar

#### Scenario: Old runs are pruned

- **WHEN** um run concluído excede a retenção configurada
- **THEN** o daemon deixa de o listar e remove o buffer associado
- **AND** o histórico persistente da sessão mantém-se
