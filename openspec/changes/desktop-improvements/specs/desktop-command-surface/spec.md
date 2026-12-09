## Purpose

Dá ao Desktop paridade com os comandos do Telegram que fazem sentido no trabalho
local e devolve resultados estruturados para a UI, sem depender do onboarding do
Telegram.

## ADDED Requirements

### Requirement: Command parity for local work

O Desktop SHALL suportar `/usage`, `/cron` e `/stop` com a mesma semântica do
Telegram. `/cron` SHALL suportar pelo menos `list`, `review <id>`,
`pause <id>`, `resume <id>` e `del <id>`; `/stop` SHALL cancelar a execução
da sessão activa. Comandos desconhecidos SHALL devolver uma ajuda accionável.

#### Scenario: Usage of the current session

- **WHEN** o utilizador executa `/usage` no Desktop
- **THEN** o resultado mostra tokens de contexto, custo e janela da sessão actual

#### Scenario: Cron jobs are listed for the requesting user

- **WHEN** o utilizador executa `/cron list`
- **THEN** o Desktop mostra apenas os jobs do utilizador requerente
- **AND** permite as operações de pausa, retoma, revisão e remoção suportadas

#### Scenario: Stop cancels the active run

- **WHEN** o utilizador executa `/stop` numa sessão com execução activa
- **THEN** o comportamento é equivalente ao cancelamento explícito dessa sessão

### Requirement: Profile bootstrap does not depend on Telegram

No primeiro uso do Desktop, o daemon SHALL criar um perfil de utilizador com o
modo predefinido, sem exigir onboarding do Telegram. `/mode` e `/agents` SHALL
funcionar nesse perfil; se a persona canónica não existir, o fallback local
existente mantém-se.

#### Scenario: Fresh desktop profile

- **WHEN** um utilizador sem perfil usa o Desktop pela primeira vez
- **THEN** o daemon cria o perfil com o modo predefinido
- **AND** `/mode` e `/agents` funcionam sem o erro de onboarding do Telegram

#### Scenario: Change the default profile

- **WHEN** o utilizador executa `/mode <perfil>`
- **THEN** o perfil activo é actualizado e persiste para os turnos seguintes

#### Scenario: List profiles

- **WHEN** o utilizador executa `/agents`
- **THEN** o Desktop lista os perfis visíveis para o utilizador

### Requirement: Command results are structured

O daemon SHALL devolver resultados de comando num payload estruturado com tipo,
campos e um texto de fallback. O Desktop SHALL renderizar os tipos conhecidos
nativamente e usar o texto para tipos desconhecidos. Clientes antigos SHALL
continuar a receber o texto.

#### Scenario: Structured status

- **WHEN** o Desktop executa `/status`
- **THEN** o daemon devolve um payload estruturado com os campos de estado
- **AND** o Desktop renderiza o painel nativo

#### Scenario: Unknown command falls back to text

- **WHEN** o comando não tem tipo estruturado
- **THEN** o Desktop mostra o texto devolvido pelo daemon

#### Scenario: Older client compatibility

- **WHEN** um cliente que só entende texto recebe um resultado estruturado
- **THEN** o campo de texto de fallback é suficiente para mostrar o resultado

### Requirement: Command authorization is user-scoped

Comandos SHALL ser escopados ao utilizador e à sessão requerente. `/cron` SHALL
NOT expor nem alterar jobs de outro utilizador.

#### Scenario: Cross-user cron access is denied

- **WHEN** um utilizador tenta revisar ou remover um job de outro utilizador
- **THEN** o daemon recusa a operação sem revelar os detalhes do job
