## ADDED Requirements

### Requirement: Liveness probes survive ordinary stream saturation

Um `Ping` SHALL usar um slot de probe reservado, separado dos pedidos normais
e do slot de cancelamento. Com todos os slots de pedidos normais ocupados, o
`Ping` SHALL continuar a responder. Pedidos normais SHALL continuar a ser
rejeitados no limite, e o `CancelRequest` SHALL continuar disponível.

#### Scenario: Ping at the ordinary stream cap

- **WHEN** os 32 slots de pedidos normais estão ocupados e o chamador faz
  `Ping`
- **THEN** o bridge responde `pong` sem consumir um slot normal

#### Scenario: Ordinary request at the cap

- **WHEN** os 32 slots de pedidos normais estão ocupados e chega um novo pedido
  normal
- **THEN** o pedido é rejeitado com "too many active request streams"

#### Scenario: Cancellation at the cap

- **WHEN** os 32 slots de pedidos normais estão ocupados e o chamador pede
  cancelamento
- **THEN** o cancelamento continua a ser aceite no slot de controlo
