# Spec Delta: telegram-chat-action-indicator

## Purpose

Contrato do laço de indicadores de ação de chat do Telegram (typing, upload de foto, gravação de áudio): notificações repetidas em intervalo configurável enquanto o processamento decorre, com parada que não inicia trabalho de rede novo, retorna imediatamente ao chamador e não bloqueia indefinidamente em chamadas em voo.

## ADDED Requirements

### Requirement: Chat action loop notifies repeatedly and stops without new network work

O laço de indicadores de ação de chat SHALL notificar repetitivamente em intervalo configurável enquanto não for parado e SHALL NOT iniciar qualquer notificação nova após o pedido de parada. O pedido de parada SHALL retornar imediatamente (sem esperar chamadas de rede em voo), SHALL ser idempotente e SHALL NOT bloquear o chamador em rede indefinidamente; chamadas já em voo podem terminar por conta própria mas nunca são esperadas.

#### Scenario: Repeated notifications until stopped

- **WHEN** o laço está ativo com intervalo configurado e o processamento ainda não terminou
- **THEN** notificações de ação de chat são enviadas repetitivamente até o pedido de parada

#### Scenario: No new notification after stop

- **WHEN** o pedido de parada foi feito e o ticker volta a disparar (ou uma notificação em voo termina depois)
- **THEN** nenhuma notificação nova é iniciada após o pedido de parada

#### Scenario: Stop returns immediately while a notification is in flight

- **WHEN** o pedido de parada é feito enquanto uma chamada de notificação está em voo e a rede está lenta
- **THEN** o pedido de parada retorna sem esperar a chamada em voo e sem bloquear indefinidamente

#### Scenario: Stop is idempotent

- **WHEN** o pedido de parada é feito mais de uma vez para o mesmo laço
- **THEN** todas as chamadas de parada completam sem pânico nem erro
