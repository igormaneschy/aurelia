# Spec Delta

## ADDED Requirements

### Requirement: Handoff evidence uses the active branch

A confirmação de retomada SHALL considerar apenas candidatos de handoff no ramo ativo da sessão e anteriores à primeira mensagem assistant ou toolResult nesse ramo; evidência de ramos inativos SHALL NOT confirmar retomada.

#### Scenario: Handoff on active branch before assistant
- **WHEN** o ramo ativo contém um handoff do projeto antes da primeira resposta assistant ou toolResult
- **THEN** a continuidade é confirmada com a origem desse handoff

#### Scenario: Handoff only on inactive branch
- **WHEN** o handoff existe num ramo antigo e o ramo ativo não contém handoff aceito
- **THEN** a continuidade não é confirmada como retomada

#### Scenario: Handoff after assistant on active branch
- **WHEN** o ramo ativo contém um handoff posterior à primeira resposta assistant ou toolResult desse ramo
- **THEN** essa evidência não confirma retomada

### Requirement: Truncated start window is inconclusive

Quando a janela limitada de leitura da sessão (64 entradas ou 1 MiB) for truncada antes de provar o ramo ativo e a evidência, a leitura SHALL retornar estado inconclusivo e SHALL NOT inferir retomada confirmada nem ausência conclusiva.

#### Scenario: Truncated window with candidate
- **WHEN** a janela é truncada e existe um candidato de handoff dentro do trecho lido sem prova de que o ramo ativo está completo
- **THEN** a leitura retorna erro inconclusivo e a continuidade fica unknown, sem confirmar retomada

#### Scenario: Truncated window without candidate
- **WHEN** a janela é truncada antes de encontrar evidência de turno ou handoff
- **THEN** a continuidade fica unknown em vez de declarar ausência

### Requirement: Telegram pre-turn evidence snapshot is per turn

No Telegram, o snapshot de evidência de handoff anterior ao turno SHALL pertencer ao turno ou geração específico; turnos concorrentes na mesma conversa SHALL NOT sobrescrever o snapshot um do outro nem compartilhar conclusão.

#### Scenario: Concurrent turns overwrite the same conversation
- **WHEN** dois turnos da mesma conversa chamam o snapshot pré-turno antes de qualquer conclusão e ambos terminam
- **THEN** cada turno usa o snapshot da sua própria geração e a conclusão de um não consome nem nega a evidência do outro

### Requirement: Status and memory share private-chat CWD fallback

Em conversa privada Telegram sem tópico, /status SHALL resolver o diretório efetivo pela mesma cadeia de /memory, incluindo Profile.DefaultCWD como fallback; em grupo ou tópico SHALL NOT herdar DefaultCWD.

#### Scenario: Private chat with default cwd
- **WHEN** o perfil tem DefaultCWD válido e o usuário pede /status numa DM sem tópico
- **THEN** /status mostra o mesmo diretório e projeto que /memory resolve para essa conversa

#### Scenario: Group or topic does not inherit default cwd
- **WHEN** o perfil tem DefaultCWD válido e o comando ocorre num grupo ou tópico sem /cwd explícito
- **THEN** nem /status nem /memory usam DefaultCWD como diretório herdado