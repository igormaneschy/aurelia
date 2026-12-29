## ADDED Requirements

### Requirement: Session stats failures are typed and classified
Falhas de `get-session-stats` SHALL ser erro tipado (`missing`, `unsupported`, `transient` ou `protocol`) que preserva a causa. `missing` SHALL vir somente do código `session_resume_missing` ou de conteúdo vazio, nunca de texto. Somente `transient` SHALL ser repetido, no máximo duas vezes, dentro do mesmo contexto. Conteúdo vazio SHALL NOT ser sucesso. Cache e descarte de sessão temporária permanecem.

#### Scenario: Empty stats content is not success
- **WHEN** o bridge responde `get-session-stats` sem conteúdo
- **THEN** o chamador recebe erro com kind `missing`, não `nil` sem erro

#### Scenario: Structured resume code yields missing
- **WHEN** o bridge responde `get-session-stats` com erro de código `session_resume_missing`
- **THEN** o chamador recebe erro com kind `missing`

#### Scenario: Uncoded error is not missing
- **WHEN** o bridge responde `get-session-stats` com erro sem código, cuja mensagem menciona sessão ausente
- **THEN** o chamador recebe erro com kind `protocol`, sem casar o texto da mensagem

#### Scenario: Only transient failures retry
- **WHEN** a chamada falha com timeout de transporte
- **THEN** a chamada é repetida no máximo duas vezes; uma resposta `unsupported`, `missing` ou `protocol` não é repetida

#### Scenario: Rejection without a code is protocol
- **WHEN** o bridge rejeita `get-session-stats` com erro sem código
- **THEN** o chamador recebe kind `protocol`; nenhum caminho produz `unsupported` hoje, porque o bundle é embutido e versionado com o binário Go e nenhum código novo foi adicionado

#### Scenario: Open I/O failure is not reported as missing
- **WHEN** a abertura de uma sessão explícita falha com erro de E/S (errno como `EACCES`, `EIO` ou `EMFILE`)
- **THEN** stats recebe erro `protocol` sem código `session_resume_missing`, porque a sessão pode abrir depois; a consulta mantém o código

#### Scenario: Not found or invalid session content is missing
- **WHEN** a sessão explícita não é encontrada, falha com `ENOENT` ou `ENOTDIR`, ou o conteúdo do arquivo não é uma sessão válida (não-vazio sem entradas de sessão, como cabeçalho inválido)
- **THEN** stats recebe `missing` com código `session_resume_missing`; conteúdo que não é sessão válida conta como não retomável

#### Scenario: Expired context is not retried
- **WHEN** a chamada falha com contexto expirado ou cancelado
- **THEN** a função retorna sem nova tentativa

#### Scenario: Cause remains inspectable
- **WHEN** o chamador inspeciona o erro retornado
- **THEN** `errors.As` obtém `SessionStatsError` e `errors.Is` alcança a causa original
