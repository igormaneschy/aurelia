# Spec Delta

## ADDED Requirements

### Requirement: Per-execution token units

O histórico SHALL separar turnos e tokens de entrada e saída por execução, identificando contagens desconhecidas.

#### Scenario: Consumo conhecido
- **WHEN** uma execução usa dois turnos, 900 tokens de entrada e 100 de saída sem cache
- **THEN** o histórico mostra 1000 tokens e dois turnos

#### Scenario: Sessão retomada
- **WHEN** os contadores incluem consumo anterior
- **THEN** somente o incremento verificável é atribuído à execução e valores históricos ambíguos ficam sem estimativa

## MODIFIED Requirements

### Requirement: Delivery outcome is separate from execution outcome
O status da execução SHALL refletir apenas o run do agente. O resultado da entrega SHALL ser registrado separadamente como sucesso, falha, sem destino ou ignorada por ausência de conteúdo, e uma falha de entrega SHALL NOT reescrever uma execução bem-sucedida como falha.

#### Scenario: Delivery fails after a successful run
- **WHEN** a execução termina com sucesso e o envio ao Telegram falha
- **THEN** a execução SHALL permanecer com status de sucesso e a falha de entrega SHALL ficar visível separadamente

#### Scenario: Job has no delivery target
- **WHEN** o job não tem chat de destino
- **THEN** a execução SHALL ser registrada com entrega “sem destino”, não como falha de execução

#### Scenario: Empty successful output
- **WHEN** o destino está configurado e a execução bem-sucedida produz saída vazia
- **THEN** nenhum envio ocorre e a entrega aparece como ignorada por ausência de conteúdo, mantendo o sucesso da execução
