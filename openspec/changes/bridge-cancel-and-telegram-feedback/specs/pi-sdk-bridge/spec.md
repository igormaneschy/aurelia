## ADDED Requirements

### Requirement: Concurrent cancellations coalesce per target and bridge instance
Cancelamentos concorrentes para o mesmo request ID alvo na mesma instância/geração de processo do bridge SHALL ser agrupados numa única operação de cancelamento. Chamadores distintos do mesmo alvo SHALL observar o mesmo desfecho confirmado, sem consumir um segundo slot de controle. Alvos distintos e o comando `abort` de sessão SHALL NOT ser agrupados.

#### Scenario: Watcher and proxy cancel the same target
- **WHEN** o watcher do pipeline e o cancelamento automático do proxy disparam para o mesmo request ID alvo na mesma instância do bridge
- **THEN** apenas um comando de cancelamento é enviado ao processo
- **AND** o slot de controle único não recusa o segundo pedido por duplicidade do mesmo alvo

#### Scenario: Concurrent callers share one confirmed outcome
- **WHEN** dois chamadores concorrentes do mesmo alvo aguardam a confirmação
- **THEN** ambos só recebem sucesso após o acknowledgement real do bridge

#### Scenario: Distinct targets and abort are not coalesced
- **WHEN** cancelamentos concorrentes visam request IDs alvo distintos
- **THEN** cada alvo recebe sua própria operação de cancelamento
- **AND** `abort` permanece um comando de sessão separado, fora do agrupamento

#### Scenario: Teardown and reuse invalidate old flights
- **WHEN** a instância do bridge é encerrada ou substituída, ou o request ID é reutilizado
- **THEN** voos antigos são invalidados e não satisfazem nem bloqueiam a nova instância/alvo
- **AND** chamadores antigos são liberados com erro, sem sucesso falso

### Requirement: Cancellation respects individual deadlines and never fabricates success
Chamadores concorrentes agrupados SHALL respeitar o deadline e o cancelamento de contexto de cada um individualmente. A operação só SHALL reportar sucesso quando o bridge confirmar o cancelamento; erro, timeout, contexto expirado ou alvo encerrado sem confirmação SHALL NOT virar sucesso, e sucesso concluído SHALL NOT ser reutilizado como cache para chamadas futuras.

#### Scenario: Short deadline does not block or fake success
- **WHEN** dois chamadores compartilham o voo de cancelamento e o deadline do primeiro expira antes do acknowledgement
- **THEN** o primeiro retorna seu erro de contexto dentro do próprio deadline, sem sucesso
- **AND** o segundo aguarda e recebe o resultado real do único cancelamento enviado

#### Scenario: Rejected or unacknowledged cancellation remains an error
- **WHEN** o bridge rejeita o cancelamento ou encerra sem acknowledgement de resultado
- **THEN** os chamadores recebem erro
- **AND** nenhum retorna sucesso por otimismo

#### Scenario: Completed success is not cached
- **WHEN** um voo de cancelamento já terminou com sucesso e uma nova chamada para o mesmo alvo ocorre depois
- **THEN** a nova chamada não herda o sucesso anterior e exige novo desfecho real do bridge

### Requirement: Intentional correlated abort is distinct from PI failure
Quando um pedido PI termina com `stopReason=aborted` após intenção explícita de aborto/cancelamento correlacionada ao mesmo pedido e sessão, o bridge SHALL tratá-lo como encerramento intencional, sem emitir erro derivado de zero tokens ou ausência de trabalho. Evidência real de erro SHALL continuar sendo reportada como erro; a única exceção, sem outra evidência de falha, é a assinatura exata `OpenAI Responses stream ended before a terminal response event` em `errorMessage`.

#### Scenario: Correlated abort during streaming
- **WHEN** um aborto intencional correlacionado ao pedido ativo faz o PI terminar com `stopReason=aborted`, sem terminal do provedor e sem trabalho contabilizado
- **THEN** o bridge não classifica o término como falha por zero tokens ou ausência de trabalho
- **AND** a query encerra com um único terminal e sem mascarar erro real inexistente

#### Scenario: Real PI error is preserved
- **WHEN** o término contém `errorMessage` fora da exceção de aborto intencional, `stopReason=error` ou outra evidência de falha real, mesmo após um aborto correlacionado
- **THEN** o bridge continua reportando erro
- **AND** não converte a falha em resultado de cancelamento intencional

#### Scenario: Uncorrelated abort keeps failure checks
- **WHEN** o PI termina com `stopReason=aborted` sem intenção de aborto/cancelamento correlacionada ao mesmo pedido e sessão
- **THEN** o término não recebe a isenção de aborto intencional
- **AND** a classificação de falha existente permanece aplicável

### Requirement: Abort and cancel converge to one terminal and one cleanup
Independentemente da ordem entre `abort` e `cancel` para o mesmo pedido/sessão, o bridge SHALL emitir no máximo um evento terminal para a query, executar o cleanup/dispose da sessão uma única vez e liberar a posse do chat e o registro ativo. Após qualquer uma das ordens, o chat SHALL aceitar uma nova query com sessão nova.

#### Scenario: Abort followed by cancel
- **WHEN** o aborto correlacionado é processado e depois um cancelamento chega para o mesmo pedido
- **THEN** a query emite um único terminal
- **AND** a sessão é descartada uma única vez e o chat aceita nova query

#### Scenario: Cancel followed by abort
- **WHEN** um cancelamento é processado e depois um aborto chega para o mesmo pedido
- **THEN** não há segundo terminal nem segundo cleanup
- **AND** a sessão substituta não é descartada e o chat aceita nova query

### Requirement: Existing stream, timeout and stats cancellation contracts remain
A coalescência SHALL NOT aumentar os limites existentes (32 slots normais, 1 slot de controle, timeouts e buffers) nem alterar o contrato assíncrono de `get-session-stats` da AUR-103: cancelamento sem aguardar ack, reserva do ID até terminal/cancelamento, descarte de resultado tardio, descarte da sessão temporária, serialização/liberação da criação PI e ausência de cache, com timeout de 15 s e fail-open do pipeline preservados.

#### Scenario: Stats timeout remains asynchronous
- **WHEN** o chamador de `get-session-stats` expira e o bridge não envia acknowledgement de cancelamento
- **THEN** o chamador retorna o erro de contexto sem aguardar o ack
- **AND** a sessão temporária é descartada, resultado tardio não é entregue e stats continuam sem cache

#### Scenario: Stream limits remain unchanged
- **WHEN** os 32 slots de pedidos normais estão ocupados e chega um novo pedido normal ou um cancelamento
- **THEN** o pedido normal é rejeitado com "too many active request streams"
- **AND** o cancelamento continua aceite no slot de controle único, sem ampliar os limites

#### Scenario: Concurrent stats cancellation preserves the reservation
- **WHEN** watcher e proxy cancelam o mesmo pedido de stats simultaneamente
- **THEN** apenas um cancelamento é enviado, a reserva do ID e o terminal único permanecem
- **AND** nenhum cache ou trabalho novo é iniciado após o cancelamento