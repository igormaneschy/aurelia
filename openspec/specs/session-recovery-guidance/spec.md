# session-recovery-guidance Specification

## Purpose
Orientar o usuário após falha de estatísticas de sessão nas superfícies TUI e Telegram: recomendar `/new` somente quando a sessão armazenada não pode ser retomada (kind `missing`), oferecer nova tentativa apenas para falha transitória e nunca oferecer apagamento de histórico.

## Requirements

### Requirement: Recommend starting a new session only when the stored session cannot be resumed
As superfícies de uso e estatísticas (TUI e Telegram) SHALL recomendar `/new` somente quando a falha tiver kind `missing`, ou seja, a sessão armazenada não tem estatísticas disponíveis para retomada. Para `transient`, a mensagem SHALL oferecer nova tentativa. Para `unsupported` e `protocol`, a mensagem SHALL informar a indisponibilidade sem recomendar `/new` e sem sugerir nova tentativa. Nenhuma superfície SHALL oferecer apagamento de histórico.

#### Scenario: Missing session points to /new with history preserved
- **WHEN** a falha de estatísticas tem kind `missing`
- **THEN** a mensagem informa que `/new` inicia uma sessão nova e que o histórico é preservado

#### Scenario: Protocol error does not recommend /new
- **WHEN** a falha tem kind `protocol`
- **THEN** a mensagem informa que a resposta de uso não pôde ser lida, sem mencionar `/new` nem retry

#### Scenario: Transient failure offers retry only
- **WHEN** a falha tem kind `transient` e as tentativas automáticas se esgotaram
- **THEN** a mensagem oferece nova tentativa e não menciona `/new`

#### Scenario: No surface offers history deletion
- **WHEN** qualquer superfície exibe orientação após falha de estatísticas
- **THEN** nenhuma opção remove sessão, histórico ou arquivo de sessão
