# Spec Delta

## ADDED Requirements

### Requirement: Get-session-stats cancellation is asynchronous

O timeout de 15 segundos ou cancelamento Go de get-session-stats SHALL retornar erro de contexto ao chamador sem aguardar acknowledgement do bridge, sinalizar cancelamento assíncrono ao pedido TS correspondente e descartar resultados tardios sem emitir terminal ao pedido cancelado.

#### Scenario: Stats timeout
- **WHEN** get-session-stats excede o timeout de 15 segundos do chamador Go mesmo que o bridge não reconheça o cancelamento
- **THEN** o chamador recebe erro de contexto sem aguardar ack, o cancelamento é sinalizado ao pedido TS e um resultado posterior é descartado sem novo terminal

#### Scenario: Explicit cancellation
- **WHEN** o contexto do chamador é cancelado antes de get-session-stats terminar
- **THEN** o chamador retorna sem aguardar ack e eventos tardios do pedido cancelado não são entregues

### Requirement: Cancelled stats request prevents new work and disposes resources

Após receber cancelamento, get-session-stats SHALL impedir novo trabalho (bind de extensões, leitura de stats ou emissão de resultado) e SHALL descartar a sessão temporária já criada quando a etapa PI não abortável terminar; não se promete interromper sincronamente uma criação PI em curso.

#### Scenario: Cancel before creation starts
- **WHEN** o pedido de stats é cancelado antes de iniciar a criação da sessão PI
- **THEN** nenhuma sessão temporária é criada ou publicada

#### Scenario: Cancel during non-abortable creation
- **WHEN** o pedido de stats é cancelado durante uma etapa PI que não pode ser abortada
- **THEN** o handler não inicia bind/leitura/resultado novo, descarta a sessão quando a criação retorna e liberta o lock de criação

#### Scenario: Late result after cancellation
- **WHEN** uma leitura de stats termina depois do cancelamento do pedido
- **THEN** nenhum resultado ou erro terminal tardio é emitido para o pedido cancelado

### Requirement: PI session creation lock is always released

O bridge SHALL serializar criações de sessão PI com um lock e libertá-lo em sucesso, erro ou cancelamento; uma criação seguinte SHALL progredir e não haverá duas criações concorrentes sobrepostas.

#### Scenario: Creation failure releases lock
- **WHEN** a criação de sessão PI falha
- **THEN** o lock é libertado e uma criação seguinte prossegue sem esperar indefinidamente

#### Scenario: Creation cancellation releases lock
- **WHEN** uma criação de sessão é cancelada durante a espera ou durante uma etapa PI não abortável
- **THEN** o lock é libertado quando a criação corrente termina e a próxima criação começa após o término da anterior sem sobreposição

#### Scenario: Concurrent query and stats creation
- **WHEN** uma query e uma coleta de stats precisam criar sessão ao mesmo tempo
- **THEN** as criações são serializadas e ambas progridem sem deadlock

### Requirement: Session stats remain on-demand without cache

get-session-stats SHALL abrir ou resolver a sessão e devolver estatísticas atuais por pedido; o bridge SHALL NOT cachear resultados de stats nem reter sessão temporária entre pedidos.

#### Scenario: Sequential stats reflect current session
- **WHEN** dois pedidos de stats leem a mesma sessão em momentos diferentes em que os dados mudaram
- **THEN** cada resposta reflete a leitura do seu pedido

#### Scenario: Temporary session is disposed
- **WHEN** get-session-stats termina com sucesso ou erro
- **THEN** a sessão temporária não permanece registrada para reutilização