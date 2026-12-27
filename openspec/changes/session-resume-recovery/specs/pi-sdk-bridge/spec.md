## ADDED Requirements

### Requirement: Session stats failures are typed and classified
Falhas de `get-session-stats` SHALL ser retornadas como erro tipado com kind `missing`, `unsupported`, `transient` ou `protocol`, preservando a causa original. Conteúdo vazio SHALL NOT ser tratado como sucesso com stats nulas. Somente `transient` SHALL ser repetido, com limite fixo; as regras de ausência de cache e de descarte de sessão temporária SHALL permanecer.

#### Scenario: Empty stats content is not success
- **WHEN** o bridge responde `get-session-stats` sem conteúdo
- **THEN** o chamador recebe erro com kind `missing`, não `nil` sem erro

#### Scenario: Only transient failures retry
- **WHEN** a chamada falha com timeout de transporte
- **THEN** a chamada é repetida no máximo duas vezes; uma resposta `unsupported` ou `protocol` não é repetida

#### Scenario: Cause remains inspectable
- **WHEN** o chamador inspeciona o erro retornado
- **THEN** `errors.As` obtém `SessionStatsError` e `errors.Is` alcança a causa original