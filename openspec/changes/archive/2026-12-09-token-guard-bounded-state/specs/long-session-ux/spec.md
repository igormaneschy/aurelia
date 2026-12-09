## ADDED Requirements

### Requirement: TokenGuard state is bounded and configurable

O estado de acompanhamento por sessão do TokenGuard SHALL permanecer limitado
durante todo o uptime do daemon, sem depender de `Reset`, e SHALL preservar as
sessões usadas mais recentemente. O número de leituras consecutivas sem redução
significativa que dispara a escalada para compactação SHALL vir da policy
configurada; quando a policy não define um valor, o default SHALL ser três.

#### Scenario: Many sessions without reset stay bounded

- **WHEN** mais sessões do que o limite configurado cruzam o limiar de atenção
  sem que as antigas chamem `Reset`
- **THEN** o estado mantém-se limitado e a sessão usada mais recentemente
  continua acompanhada

#### Scenario: Policy controls the compact threshold

- **WHEN** a policy define `large_turns_before_compact` com um valor diferente
  do default
- **THEN** a escalada para compactação acontece exactamente após esse número de
  leituras consecutivas sem redução

#### Scenario: Missing threshold uses the default

- **WHEN** a configuração não define `large_turns_before_compact`
- **THEN** a policy usa o default de três leituras sem redução