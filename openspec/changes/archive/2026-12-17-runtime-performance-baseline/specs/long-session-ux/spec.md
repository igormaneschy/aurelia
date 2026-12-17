# Spec Delta

## ADDED Requirements

### Requirement: Lifecycle stats baseline uses aggregate bounded telemetry

A linha de base de 24 a 48 horas do lifecycle SHALL ser calculada apenas de agregados do runlog existente (tentativas, sucessos, falhas por classe, latência p50 e p95 e tamanho da amostra), sem prompts, memória, caminhos ou texto cru.

#### Scenario: Valid sample is aggregated
- **WHEN** existe uma janela de 24 a 48 horas com eventos de lifecycle tentados
- **THEN** o relatório apresenta janela, tentativas, sucessos, falhas por classe, latência p50 e p95 e tamanho da amostra sem conteúdo pessoal

#### Scenario: Insufficient sample
- **WHEN** a janela contém zero eventos ou amostra insuficiente para p50 e p95
- **THEN** o relatório declara amostra insuficiente e não inventa valores nem estimativas

### Requirement: Baseline measurement is reproducible and read-only

A coleta de linha de base SHALL ser somente leitura e registrar a janela exata, a consulta e o comando reproduzível; nenhum código, schema, configuração ou dado do runlog SHALL ser alterado pela medição.

#### Scenario: Re-run over the same window
- **WHEN** a mesma consulta é executada novamente com a mesma janela e base já parada
- **THEN** os agregados são os mesmos e o banco permanece sem escrita

#### Scenario: No optimization implied
- **WHEN** a linha de base é registrada
- **THEN** a change não altera timeout, cache ou código de produção com base apenas na medição