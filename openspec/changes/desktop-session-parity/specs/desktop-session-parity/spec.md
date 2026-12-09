## ADDED Requirements

### Requirement: Desktop uses the canonical persona identity

O cliente Desktop SHALL usar o `PersonaUserID` canónico resolvido pelo daemon em
todas as listagens e leituras de sessão, em vez de `os.Getuid()`. Quando não
existe persona configurada, SHALL usar o fallback local documentado.

#### Scenario: Listing uses the persona identity

- **WHEN** o Desktop pede a lista de sessões com uma persona configurada
- **THEN** o histórico e os metadados são lidos com o mesmo `UserID` usado pelo
  pipeline e pelo Telegram

#### Scenario: No persona falls back to the local user

- **WHEN** não existe `PersonaUserID` configurado
- **THEN** o Desktop usa o fallback local (`os.Getuid()`) sem falhar

### Requirement: Interrupted-session notices respect surface boundaries

O aviso de retoma do Telegram SHALL NOT enviar para IDs locais (TUI/Desktop,
negativos). O Desktop SHALL expor o estado frio/interrompido da sessão
seleccionada e mostrar um aviso informativo, sem retomar automaticamente.

#### Scenario: Telegram skips local IDs

- **WHEN** o daemon reinicia com sessões locais frias no store
- **THEN** o aviso de retoma só é enviado para chats do Telegram (IDs positivos)

#### Scenario: Desktop shows a cold-session notice

- **WHEN** o utilizador selecciona no Desktop uma sessão com `session_file` e
  sem execução activa
- **THEN** o Desktop mostra um aviso de sessão interrompida/fria
- **AND** não inicia uma retoma automática

### Requirement: Local execution concurrency is per session

Uma execução local numa sessão SHALL NOT impedir a execução noutra sessão local.
O cancelamento SHALL afectar apenas a sessão alvo.

#### Scenario: Two sessions run concurrently

- **WHEN** duas sessões locais enviam um pedido antes de a outra terminar
- **THEN** ambas progridem, cada uma com o seu estado de execução

#### Scenario: Cancel is scoped to the session

- **WHEN** o utilizador cancela a execução de uma sessão
- **THEN** as outras execuções locais continuam