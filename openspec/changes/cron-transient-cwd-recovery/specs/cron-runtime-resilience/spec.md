## MODIFIED Requirements

### Requirement: Invalid approved cwd fails closed
Se o diretório efetivo aprovado deixar de existir ou ficar inválido no momento do dispatch, o runtime SHALL bloquear a execução e manter o job pendente, em vez de executar silenciosamente com menos permissões. Isso vale para indisponibilidade transitória e para invalidação definitiva.

#### Scenario: Approved directory is removed
- **WHEN** o cwd aprovado é removido entre a aprovação e o dispatch
- **THEN** o job SHALL NOT executar em read-only silencioso; o dispatch SHALL falhar fechado, o grant SHALL ser revogado e o job SHALL ficar pendente de nova revisão

## ADDED Requirements

### Requirement: Transient cwd unavailability is retried without losing the grant
Somente quando a falha do cwd aprovado for classificada como transitória por erro de sistema comprovado, o runtime SHALL NOT montar requisição ao bridge com cwd vazio, SHALL NOT executar com permissões reduzidas, SHALL NOT consumir a ocorrência e SHALL preservar o grant. Em cada tentativa posterior, o runtime SHALL revalidar `definition_hash`, `policy_hash` e o claim com o cwd real antes de executar, e SHALL NOT repetir a tentativa dentro da mesma chamada de dispatch.

#### Scenario: Transient error keeps the grant
- **WHEN** o diretório aprovado falha com erro transitório comprovado no dispatch
- **THEN** nenhuma requisição ao bridge é emitida, a ocorrência não é consumida e o grant permanece armazenado

#### Scenario: Recovery revalidates both hashes before executing
- **WHEN** o diretório volta a existir antes de um tick posterior
- **THEN** o runtime recalcula `definition_hash`, `policy_hash` e o claim e só executa a ocorrência uma única vez se todos coincidirem

#### Scenario: Definitive or unknown failure revokes
- **WHEN** a falha do cwd é definitiva ou não está classificada como transitória
- **THEN** o grant é revogado, o job permanece pendente e nenhuma execução ocorre