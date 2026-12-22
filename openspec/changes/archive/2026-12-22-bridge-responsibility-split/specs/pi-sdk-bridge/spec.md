# Spec Delta

## ADDED Requirements

### Requirement: Bridge query decomposition preserves protocol and extension runtime

A separação de responsabilidades da query do bridge SHALL preservar o protocolo NDJSON de comandos e eventos, a validação de requests, o estado por chat e o carregamento de tools de extensão; o build SHALL manter o PI SDK externo e o banner que garantem a resolução de módulos do SDK.

#### Scenario: Query protocol remains unchanged
- **WHEN** o bridge recebe query, cancelamento, follow-up ou steer válidos
- **THEN** os eventos e resultados emitidos mantêm os mesmos campos, correlação e terminal único

#### Scenario: Invalid request remains rejected
- **WHEN** o bridge recebe request inválido ou comando desconhecido
- **THEN** responde com o mesmo erro sanitizado sem executar o SDK

#### Scenario: Extension loading after build
- **WHEN** o bundle é reconstruído com o script do projeto e o PI SDK permanece externo com o banner de createRequire
- **THEN** as extensões do PI SDK continuam a carregar e a fonte/bundle sincronizados passam nos testes do bridge