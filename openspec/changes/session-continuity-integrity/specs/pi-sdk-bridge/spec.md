## ADDED Requirements

### Requirement: Follow-up acknowledgement is typed and validated

O bridge MUST emitir `follow_up_status` tipado para `follow-up` (texto e/ou
documento): `queued` apenas após enfileirar e `no_active_session` quando não há
sessão; falhas MUST ser emitidas como evento `error`. O caller Go MUST confirmar
a fila apenas quando `follow_up_status == "queued"` **e** `content` for
compatível; texto sozinho não é confirmação. Outros resultados MUST produzir um
desfecho acionável sem confirmação.

#### Scenario: follow-up enqueued

- **WHEN** existe uma sessão activa e o PI aceita o follow-up
- **THEN** o bridge emite `result` com `follow_up_status == "queued"` e
  `content` compatível com `follow-up queued`
- **AND** o caller pode confirmar que a mensagem entrou na fila

#### Scenario: no active session is not a queue confirmation

- **GIVEN** não existe sessão activa para a chave do pedido
- **WHEN** o comando `follow-up` é recebido
- **THEN** o bridge emite `follow_up_status == "no_active_session"` (não
  `queued`)
- **AND** o caller não envia “Adicionado à fila” nem confirma a mensagem como
  enfileirada
- **AND** o caller apresenta um erro acionável ou reclassifica o pedido como
  novo turno apenas quando o slot de execução está livre

#### Scenario: targeted follow-up mismatch is an error

- **GIVEN** um follow-up direccionado a um `target_request_id`
- **WHEN** a sessão alvo mudou, terminou ou pertence a outro cwd
- **THEN** o bridge emite `error`
- **AND** nenhum resultado de fila nem `follow_up_status == "queued"` é emitido

#### Scenario: queue rejection is an error

- **GIVEN** uma sessão activa cujo `followUp` rejeita o pedido
- **WHEN** o bridge processa o comando
- **THEN** o bridge emite `error` com mensagem redigida
- **AND** nenhum `follow_up_status == "queued"` é emitido
- **AND** o caller não confirma a mensagem como enfileirada

### Requirement: Explicit resume-missing fails without adopting a session

Quando um pedido fornece explicitamente um `session_file`/`resume` que existe
como referência mas não pode ser aberto, o bridge MUST falhar com um erro
estruturado `session_resume_missing` e MUST NOT criar nem adoptar uma nova
sessão em substituição. Criar uma sessão nova continua permitido apenas quando
o pedido não tem resume explícito ou quando a criação é pedida por uma operação
explícita de sessão nova.

#### Scenario: resume file missing

- **GIVEN** um pedido com `resume` a apontar para um ficheiro inexistente
- **WHEN** o bridge resolve a sessão
- **THEN** emite `error` com código `session_resume_missing`
- **AND** não cria uma sessão nova
- **AND** não emite eventos de uma sessão substituta

#### Scenario: resume file corrupt

- **GIVEN** um `session_file` existente mas inválido/corrompido
- **WHEN** o bridge tenta abri-lo
- **THEN** emite `error` com código `session_resume_missing`
- **AND** não apaga nem substitui o ficheiro original

#### Scenario: no explicit resume still creates a session

- **GIVEN** um pedido sem `resume` e sem continuação implícita
- **WHEN** o bridge cria a sessão
- **THEN** uma sessão nova é criada normalmente

#### Scenario: explicit new session still creates

- **GIVEN** uma operação explícita de sessão nova (`/new` ou equivalente)
- **WHEN** a sessão é criada
- **THEN** uma sessão nova é criada e adoptada, independentemente do ponteiro
  anterior
