# telegram-delivery Specification

## Purpose

Entrega, recuperação e interrupção de respostas em conversas Telegram.

## Requirements

### Requirement: Delivery confirmation and recovery

O Telegram SHALL confirmar sucesso apenas após entregar todas as partes. O histórico SHALL distinguir geração, falha total, parcial e entrega incerta.

#### Scenario: Primeira parte falha
- **WHEN** o envio é recusado antes de qualquer confirmação
- **THEN** o histórico registra falha de entrega sem reação de sucesso

#### Scenario: Retomar entrega parcial
- **WHEN** a segunda de três partes falha e o autor pede recuperação na mesma conversa
- **THEN** apenas as partes pendentes disponíveis são reenviadas na ordem original, sem executar o agente

#### Scenario: Confirmação perdida
- **WHEN** não há certeza de que o Telegram recebeu uma parte
- **THEN** o usuário vê o risco de duplicidade antes de decidir reenviar

#### Scenario: Recuperação indisponível
- **WHEN** o conteúdo expirou ou o pedido vem de outro escopo
- **THEN** nenhum conteúdo é reenviado e a indisponibilidade é informada

### Requirement: Transient failures preserve formatting

A entrega SHALL manter o tópico e o formato nas tentativas transitórias e respeitar cancelamento.

#### Scenario: Limite temporário
- **WHEN** o Telegram informa tempo de espera
- **THEN** a próxima tentativa respeita o prazo e mantém HTML

#### Scenario: Marcação recusada
- **WHEN** o Telegram rejeita a formatação
- **THEN** a parte é reenviada como texto legível sem tags artificiais

#### Scenario: Parada durante espera
- **WHEN** o usuário interrompe a resposta antes da próxima tentativa
- **THEN** o envio pendente é interrompido sem confirmar sucesso

### Requirement: Confirmation reaction is optional non-blocking feedback
Feedback de reação do Telegram SHALL ser opcional e não bloqueante: a resposta ou o comando do usuário SHALL ser entregue e considerado concluído mesmo quando a reação falha, expira ou é recusada. A confirmação SHALL usar um emoji aceito pela API de reações do Telegram; o emoji ✅, associado ao `REACTION_INVALID` 400 observado, SHALL NOT ser usado como reação de confirmação.

#### Scenario: Usage confirmation uses supported reaction
- **WHEN** o usuário envia `/usage` e o caminho real de confirmação reage à mensagem
- **THEN** a reação de confirmação usa um emoji aceito pela API de reações do Telegram
- **AND** a resposta de uso é entregue normalmente, sem reação ✅

#### Scenario: Slow or failing reaction does not block the command
- **WHEN** o endpoint de reações atrasa ou falha durante `/usage` ou outro comando confirmado
- **THEN** a resposta do comando é entregue e o handler conclui sem aguardar indefinidamente a reação
- **AND** a falha opcional não altera o resultado do comando

### Requirement: REACTION_INVALID is non-retryable and bounded per chat and emoji
Uma recusa 400 `REACTION_INVALID` do Telegram para uma reação opcional SHALL ser tratada como definitiva e não retryable: sem retry automático, sem loop e sem repetição de erro/log para o mesmo chat e emoji. A supressão SHALL ser limitada ao par chat+emoji afetado, com estado limitado, e SHALL NOT desligar reações globalmente para outros chats, emojis ou confirmações.

#### Scenario: Repeated command in the same chat does not repeat the error
- **WHEN** o Telegram responde 400 `REACTION_INVALID` para a confirmação de `/usage` e o usuário envia `/usage` novamente no mesmo chat
- **THEN** a reação recusada não é tentada de novo para o mesmo par chat+emoji
- **AND** o erro não é logado repetidamente e a resposta de uso continua sendo entregue

#### Scenario: Other chats and emojis remain unaffected
- **WHEN** um par chat+emoji recebeu `REACTION_INVALID`
- **THEN** reações de confirmação em outro chat ou com outro emoji continuam sendo tentadas
- **AND** as reações não são desativadas globalmente

#### Scenario: Bounded suppression state
- **WHEN** muitos chats distintos recebem `REACTION_INVALID`
- **THEN** o estado de supressão permanece limitado, sem crescimento ilimitado por chat
- **AND** a política de feedback opcional continua válida para os demais chats

### Requirement: Real reaction failures are preserved and redacted
Falhas reais de reação que não sejam `REACTION_INVALID` (rede, timeout, 5xx, autenticação ou limite de taxa) SHALL continuar sendo reportadas/logadas como falhas, sem transformar o comando em erro para o usuário. Erros e logs de reação SHALL NOT expor token do bot, URL com token ou segredo; erros retornados SHALL preservar a identidade de sentinelas de contexto suportadas.

#### Scenario: Server and network failures remain visible
- **WHEN** o endpoint de reações responde 500 ou falha por rede durante um comando
- **THEN** a falha real é reportada/logada como falha, não suprimida como `REACTION_INVALID`
- **AND** a resposta do comando continua sendo entregue sem loop de retry

#### Scenario: Token-bearing errors are redacted
- **WHEN** um erro de reação contém a URL `https://api.telegram.org/bot<token>/setMessageReaction` ou outro segredo conhecido
- **THEN** o log e o erro renderizado não contêm o token ou segredo
- **AND** sentinelas de contexto suportadas permanecem identificáveis por `errors.Is` quando retornadas
