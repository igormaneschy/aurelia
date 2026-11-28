## ADDED Requirements

### Requirement: Provider fallback preserves the primary session

Quando um erro de provider aciona o fallback, o sistema MUST preservar a
sessão do provider principal e o seu ponteiro guardado: nem limpo, nem
reescrito, nem sobrescrito; a sessão do fallback MUST NOT ser adoptada. A
mensagem no fallback inicia uma sessão nova só para esse turno (sessões não
são portáveis entre providers); a próxima mensagem volta ao principal com
checkpoint.

#### Scenario: fallback turn then return to primary

- **GIVEN** uma sessão activa no provider principal e um erro de provider
  recuperável
- **WHEN** a próxima mensagem corre no provider de fallback
- **THEN** o ponteiro de sessão principal guardado não é sobrescrito pela
  sessão do fallback
- **AND** a mensagem seguinte volta ao provider principal com checkpoint

#### Scenario: fallback session is not adopted

- **GIVEN** um run em provider de fallback que emite `session_file` próprio
- **WHEN** o run termina
- **THEN** o ponteiro guardado do provider principal permanece intacto

### Requirement: Process-death retry preserves partial output and restarts loop safety

Quando o retry por process death retoma um run, o sistema MUST preservar o
texto `partialAssistant` já emitido antes do process death (nenhum output já
mostrado se perde) e MUST reiniciar/resetar o loop detector para o novo run —
nenhum estado de detecção do run anterior vaza para o retry, e loops no retry
são detectados independentemente.

#### Scenario: process death mid-stream preserves partial assistant text

- **GIVEN** um run com texto parcial já emitido
- **WHEN** o bridge morre a meio do stream e o retry retoma
- **THEN** o texto parcial já mostrado não se perde
- **AND** o output final não duplica nem trunca o que já foi emitido

#### Scenario: retry run starts a fresh loop detector

- **GIVEN** um run anterior com estado de loop detector
- **WHEN** o retry inicia um novo run
- **THEN** o loop detector é reiniciado para o novo run
- **AND** repetições dentro do retry são detectadas sem contaminação do run
  morto
