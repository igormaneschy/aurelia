## ADDED Requirements

### Requirement: Approval grant is revoked on definition or policy change, except proven transient unavailability
Um grant de aprovação SHALL ser revogado quando o `definition_hash` ou o `policy_hash` efetivo do dispatch divergir do aprovado. A única exceção é a indisponibilidade transitória comprovada do cwd aprovado, que SHALL preservar o grant sem alterar o claim. Nenhuma outra condição SHALL preservar o grant.

#### Scenario: Policy change revokes the grant
- **WHEN** a lista de ferramentas permitidas ou a configuração de segurança muda depois da aprovação
- **THEN** o `policy_hash` diverge, o grant é revogado e o job exige nova revisão humana

#### Scenario: Proven transient unavailability keeps the grant
- **WHEN** o cwd aprovado está indisponível por erro transitório comprovado no dispatch
- **THEN** o grant permanece armazenado e o claim não é alterado

#### Scenario: Definition change revokes the grant
- **WHEN** a definição do job, incluindo `cwd`, é alterada depois da aprovação
- **THEN** o grant é revogado e o job exige nova revisão humana