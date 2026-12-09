# desktop-session-parity Specification

## Purpose

Garante que o Desktop usa a identidade canónica da persona e que os avisos
de sessão interrompida respeitam a fronteira entre o Telegram e as superfícies
locais.

## Requirements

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
