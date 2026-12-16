# Spec Delta

## ADDED Requirements

### Requirement: Cron prompts exclude legacy durable memory files

O runtime de cron SHALL NOT ler MEMORY.md nem arquivos .md de memória durável para montar o system prompt de um job; ai-memory permanece a fonte durável única.

#### Scenario: Legacy files exist in memory directory
- **WHEN** o diretório de memória contém MEMORY.md e outros arquivos .md e um job de cron é preparado
- **THEN** o system prompt do job não contém o conteúdo desses arquivos duráveis

#### Scenario: Persona remains available
- **WHEN** um job de cron é preparado com persona configurada
- **THEN** o system prompt continua a conter a persona fornecida pelo construtor canónico sem depender da leitura de MEMORY.md

### Requirement: Cron preserves intentional persona and playbook

O prompt de cron SHALL continuar a incluir a persona e o playbook intencional fornecidos pelo construtor canónico; remover a injeção de memória legada SHALL NOT apagar ou migrar arquivos do diretório de memória.

#### Scenario: Intentional playbook is injected
- **WHEN** a persona canónica inclui OWNER_PLAYBOOK.md ou LESSONS_LEARNED.md
- **THEN** o prompt de cron continua a conter esse conteúdo intencional

#### Scenario: Files remain untouched
- **WHEN** o runtime de cron prepara um job
- **THEN** nenhum arquivo do diretório de memória é apagado, movido ou reescrito