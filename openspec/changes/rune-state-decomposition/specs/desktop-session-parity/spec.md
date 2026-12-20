# Spec Delta

## ADDED Requirements

### Requirement: Rune state decomposition preserves session behavior

A separação das responsabilidades de estado do Rune SHALL preservar o comportamento observável de sessões, histórico, fila, streaming, cancelamento, reconexão, notificações, arquivos e downloads, sem alterar o protocolo IPC ou o estado persistido.

#### Scenario: Event categories produce equivalent state and jobs
- **WHEN** eventos de sessão, histórico, streaming, fila, arquivos, comandos ou downloads são aplicados
- **THEN** o estado resultante e os jobs retornados são os mesmos do comportamento anterior à separação

#### Scenario: Session and queue regressions remain green
- **WHEN** os cenários de troca de sessão, fila, cancelamento confirmado, reconexão com attach e cartões de arquivo são executados
- **THEN** todos mantêm o resultado observável anterior sem duplicar execuções ou mensagens