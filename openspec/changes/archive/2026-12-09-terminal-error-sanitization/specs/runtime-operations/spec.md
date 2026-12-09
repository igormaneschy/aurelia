## ADDED Requirements

### Requirement: Terminal bridge errors are sanitized

Quando um evento terminal de erro do bridge é apresentado ao utilizador, a
mensagem SHALL omitir o texto cru do provider. O daemon SHALL registar o erro
cru redigido para diagnóstico. Categorias conhecidas SHALL manter uma mensagem
segura e acionável.

#### Scenario: Unknown terminal error is generic

- **WHEN** o bridge devolve um erro terminal que não corresponde a nenhuma
  categoria conhecida
- **THEN** o chat mostra uma mensagem genérica e não contém o texto cru, JSON ou
  detalhe interno do provider

#### Scenario: Known terminal error keeps guidance

- **WHEN** o erro terminal corresponde a auth, transitório, modelo, contexto ou
  transporte
- **THEN** o chat mostra a mensagem segura da categoria, sem interpolar o texto
  cru

#### Scenario: Raw error stays in the journal

- **WHEN** o erro terminal é apresentado ao utilizador
- **THEN** o erro cru redigido continua registado no journal e no runlog para
  diagnóstico
