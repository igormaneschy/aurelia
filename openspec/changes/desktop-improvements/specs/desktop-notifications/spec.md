## Purpose

Informa o utilizador quando uma execução em background termina e mostra o que
ficou por ler, sem prometer push com a aplicação fechada.

## ADDED Requirements

### Requirement: Completion notification while the app is running

Quando o app está a correr e um run termina numa sessão que não está em foco, o
Desktop SHALL emitir uma notificação com o nome da sessão e o desfecho. Abrir a
notificação SHALL focar a sessão correspondente.

#### Scenario: Background session finishes

- **WHEN** uma sessão em background termina enquanto o utilizador trabalha noutra
- **THEN** o Desktop mostra uma notificação com o nome da sessão e o desfecho

#### Scenario: Open the notification

- **WHEN** o utilizador abre a notificação
- **THEN** o Desktop foca a sessão que terminou

### Requirement: Unread result state per session

O Desktop SHALL manter um indicador de resultado por ler por sessão, limpo
quando a sessão é aberta. O estado SHALL sobreviver a reinícios do app.

#### Scenario: Result arrives while the app is closed

- **WHEN** um run termina com o app fechado e o utilizador reabre
- **THEN** a sessão mostra o indicador de resultado por ler

#### Scenario: Opening the session clears the indicator

- **WHEN** o utilizador abre a sessão com resultado por ler
- **THEN** o indicador desaparece e o resultado é mostrado

### Requirement: No push while the app is fully closed

Com o app totalmente fechado, o daemon SHALL NOT tentar push para o Mac. O
resultado SHALL ficar disponível para reatar e aparecer como não lido na próxima
abertura.

#### Scenario: Run completes after the app quits

- **WHEN** o app está totalmente fechado e um run termina
- **THEN** não é enviada notificação para o Mac
- **AND** o resultado fica disponível para reatar na próxima abertura
