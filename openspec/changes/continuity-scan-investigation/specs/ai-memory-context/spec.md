# Spec Delta

## MODIFIED Requirements

### Requirement: Pre-turn continuity scan is measured before optimization

O scan pré-turno de evidência de handoff SHALL ser medido por amostra agregada (duração, bytes, entradas, truncamentos e estados confirmado, ausente e unknown) sem caminhos, prompts ou conteúdo; percentis (p50/p95) SHALL ser calculados somente com no mínimo 100 registros de scan em janela UTC half-open. Nenhuma otimização ou cache SHALL ser introduzido sem evidência de custo relevante.

#### Scenario: Aggregate sample is reported
- **WHEN** uma amostra de scans pré-turno é coletada
- **THEN** o relatório contém apenas agregados numéricos e de estado, sem identificar sessões ou conteúdo de handoff

#### Scenario: No relevant cost evidence
- **WHEN** a medição não mostra custo relevante do scan
- **THEN** o comportamento atual é mantido sem adicionar cache ou reduzir a leitura

#### Scenario: Insufficient sample for percentiles
- **WHEN** a janela UTC half-open contém menos de 100 registros de scan
- **THEN** o relatório declara amostra insuficiente, não calcula p50/p95 e não infere regressão entre janelas que atravessam releases

## ADDED Requirements

### Requirement: Scan evidence flags are verified before informing decisions

A semântica de cada flag agregada do scan pré-turno (`outcome`, `truncated`, `errors`) SHALL ser verificada no código que a produz antes de a agregação embasar decisão, e a correlação SHALL usar apenas agregados numéricos e de estado, sem logs crus, identificadores de sessão/chat ou caminhos.

#### Scenario: Flag semantics trace to code
- **WHEN** agregados de scan são preparados para embasar uma decisão
- **THEN** o significado de `outcome` (confirmed/none/unknown), `truncated` e `errors` está traçado até o código que os produz

#### Scenario: Correlation stays aggregate-only
- **WHEN** a correlação é executada sobre os registros de scan
- **THEN** apenas agregados numéricos e de estado são registrados, sem logs crus, identificadores de sessão/chat, caminhos ou conteúdo de handoff
