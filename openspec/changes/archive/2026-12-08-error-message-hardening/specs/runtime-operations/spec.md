## ADDED Requirements

### Requirement: User-facing errors do not expose raw provider details

Quando um erro do provider não é classificado numa categoria conhecida, a
mensagem devolvida por `TranslateError` SHALL ser genérica e SHALL NOT incluir o
texto cru do erro. O erro cru SHALL ser registado no servidor com redacção de
segredos. Categorias conhecidas SHALL manter mensagens acionáveis.

#### Scenario: Unknown error is generic

- **WHEN** um erro do provider não corresponde a nenhuma categoria conhecida
- **THEN** a mensagem ao utilizador é genérica e não contém o texto cru do erro

#### Scenario: Known error keeps its actionable message

- **WHEN** um erro corresponde a autenticação, modelo, contexto ou transporte
- **THEN** a mensagem mantém a orientação específica da categoria

#### Scenario: Raw error is logged server-side

- **WHEN** um erro não retryable é traduzido para o utilizador
- **THEN** o erro cru redigido é registado no log do servidor para diagnóstico
