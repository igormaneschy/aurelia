## ADDED Requirements

### Requirement: Last-run recovery context is user-scoped

O estado de recuperação do último run usado no prompt, em `/status` e no painel
Desktop MUST ser seleccionado pelo utilizador da conversa, não apenas por
`chat_id`/`thread_id`. Num chat ou thread partilhado, o checkpoint de um
utilizador MUST NOT ser injectado no prompt nem apresentado a outro utilizador.
Acesso chat-wide MUST ser explícito e limitado a usos realmente owner/chat-wide.

#### Scenario: two users in one chat/thread

- **GIVEN** dois utilizadores no mesmo `chat_id`/`thread_id`, cada um com um run
  com checkpoint próprio
- **WHEN** o utilizador A constrói o prompt ou consulta o estado
- **THEN** apenas o último run do utilizador A é considerado
- **AND** o checkpoint do utilizador B não aparece no prompt, no `/status` nem
  no painel Desktop

#### Scenario: legacy rows without user scope

- **GIVEN** uma linha antiga de `run_journal` com `user_id=0` ou em falta
- **WHEN** o sistema selecciona o último run de um utilizador
- **THEN** a linha antiga não é tratada como pertencente a esse utilizador
- **AND** só é usada por um caminho explicitamente chat-wide/owner

#### Scenario: duplicate runs in the same chat

- **GIVEN** vários runs no mesmo chat/thread para o mesmo utilizador
- **WHEN** o estado de recuperação é construído
- **THEN** é escolhido o run mais recente desse utilizador
- **AND** a ordenação por `started_at`/`rowid` mantém o desempate determinista

### Requirement: Resume-missing preserves the prior session pointer

Quando um resume explícito falha porque o `session_file` não existe ou está
corrompido, Aurelia MUST preservar o ponteiro anterior, MUST NOT adoptar
silenciosamente a sessão nova devolvida pelo harness e MUST expor um estado
estruturado `session_resume_missing`. `/new` explícito continua a criar e
adoptar uma sessão nova.

#### Scenario: resume of a deleted file

- **GIVEN** um `session_file` guardado que foi apagado do disco
- **WHEN** o próximo turno tenta retomar essa sessão
- **THEN** o turno termina com `session_resume_missing`
- **AND** o ponteiro guardado não é substituído por uma sessão nova
- **AND** o utilizador recebe uma mensagem acionável de sessão fria/em falta

#### Scenario: resume of a corrupt file

- **GIVEN** um `session_file` existente mas ilegível pelo harness
- **WHEN** o turno tenta retomá-lo
- **THEN** o resultado é `session_resume_missing`
- **AND** o ficheiro original não é apagado nem sobrescrito

#### Scenario: explicit new session

- **GIVEN** um utilizador que pede explicitamente uma sessão nova
- **WHEN** `/new` é processado
- **THEN** a sessão anterior é limpa e uma sessão nova é criada e adoptada

#### Scenario: subsequent turn after a failed resume

- **GIVEN** um turno falhou com `session_resume_missing`
- **WHEN** o utilizador envia um novo pedido sem pedir `/new`
- **THEN** o sistema não finge continuar a sessão perdida
- **AND** apresenta o estado de resume em falta em vez de adoptar a sessão
  criada pelo harness
