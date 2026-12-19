# Spec Delta

## ADDED Requirements

### Requirement: Pre-turn continuity scan is measured before optimization

O scan pré-turno de evidência de handoff SHALL ser medido por amostra agregada (duração, bytes, entradas, truncamentos e estados confirmado, ausente e unknown) sem caminhos, prompts ou conteúdo; nenhuma otimização ou cache SHALL ser introduzido sem evidência de custo relevante.

#### Scenario: Aggregate sample is reported
- **WHEN** uma amostra de scans pré-turno é coletada
- **THEN** o relatório contém apenas agregados numéricos e de estado, sem identificar sessões ou conteúdo de handoff

#### Scenario: No relevant cost evidence
- **WHEN** a medição não mostra custo relevante do scan
- **THEN** o comportamento atual é mantido sem adicionar cache ou reduzir a leitura

### Requirement: Continuity scan remains bounded and read-only

O scan SHALL continuar somente leitura e limitado a 64 entradas e 1 MiB, retornando unknown quando a janela for inconclusiva e sem escrever, consumir ou cachear handoffs.

#### Scenario: Window bound exceeded
- **WHEN** a sessão excede 64 entradas ou 1 MiB antes de a evidência ser conclusiva
- **THEN** o scan para no limite e retorna estado inconclusivo sem confirmar retomada

#### Scenario: Repeated scan is side-effect free
- **WHEN** o mesmo arquivo de sessão é lido repetidamente
- **THEN** nenhum handoff é consumido, escrito ou cacheado e o resultado de evidência permanece baseado na leitura do arquivo