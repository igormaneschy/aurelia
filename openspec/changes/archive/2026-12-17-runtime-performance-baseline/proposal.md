# Proposal

## Why

AUR-005 · a instrumentação por tentativa de `session_lifecycle` (`stats_attempted`, `stats_ok`, `stats_ms`, `stats_err`) foi entregue, mas a medição de 24–48 h continua por confirmar. `stats_ms` mede a duração da chamada `GetSessionStats` por tentativa, não a duração total do turno. Sem uma linha de base agregada não se deve propor otimização de latência/desempenho nem inventar números.

## What Changes

- Definir e executar uma coleta somente leitura de 24–48 h sobre o runlog existente, restrita a agregados por tentativa: tentativas, sucessos, falhas por classe, latência p50/p95 da chamada `GetSessionStats` por tentativa (não a duração do turno) e tamanho da amostra.
- Excluir qualquer dado pessoal, prompt, JS, checkpoint, caminho ou texto de erro cru da amostra e do relatório.
- Registrar a janela exata, a consulta reproduzível e o resultado agregado, declarando amostra insuficiente quando aplicável; nenhum valor será preenchido por estimativa.
- Não introduzir cache, mudança de timeout, otimização ou novo evento nesta change sem evidência posterior.

## Capabilities

### New Capabilities

### Modified Capabilities

- `long-session-ux`: evidência de linha de base agregada e reproduzível da telemetria de stats por tentativa.

## Impact

Somente leitura de `~/.aurelia/data/runlog.db` via CLI/SQL e documentação operacional em `docs/OBSERVABILITY.md`; nenhuma alteração de código de produção, schema, configuração ou dados persistidos.