## ADDED Requirements

### Requirement: A10 — Per-turn lifecycle stats are observable and fail-open

O lifecycle SHALL recolher as estatísticas da sessão antes de cada query
interactiva com sessão existente, com timeout de 15s, usando-as apenas para a
decisão. A falha SHALL ser fail-open: decisão pelos sinais do store e TokenGuard
sem escalada. O runlog SHALL registar metadata limitada de tentativa, sucesso,
duração e classe de erro, nunca texto cru. `/usage` e a TUI SHALL continuar
on-demand e independentes deste caminho.

#### Scenario: Successful stats record bounded metadata

- **WHEN** um turno interactivo com sessão existente recolhe stats com sucesso
- **THEN** o evento `session_lifecycle` contém `stats_attempted=true`,
  `stats_ok=true` e `stats_ms` limitado
- **AND** não contém `stats_err`

#### Scenario: Stats failure is fail-open and redacted

- **WHEN** a recolha de stats falha ou devolve `nil`
- **THEN** a decisão usa os sinais do store, o TokenGuard não escala e o evento
  contém `stats_ok=false` com uma classe da allowlist
- **AND** o texto cru do erro fica apenas no journal, nunca no runlog

#### Scenario: UI usage remains on-demand

- **WHEN** o utilizador pede `/usage` ou abre o painel TUI
- **THEN** a recolha continua on-demand e independente da recolha por turno do
  lifecycle