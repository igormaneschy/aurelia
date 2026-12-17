# Design

## Context

Ver proposal.md — Why. `internal/pipeline/session_lifecycle.go` já registra em `session_lifecycle` os campos `stats_attempted`, `stats_ok`, `stats_ms` e `stats_err` (allowlist `timeout`/`bridge_error`/`nil`), com timeout de 15 s e fail-open. `docs/OBSERVABILITY.md` já descreve a tabela e uma consulta SQLite de exemplo, mas não há resultado de linha de base de 24–48 h registrado com janela/amostra. A base de código e o runlog não devem ser modificados por esta medição.

## Goals / Non-Goals

**Goals:** produzir um relatório agregado reprodutível de tentativas, sucessos, falhas por classe e latência p50/p95 da chamada `GetSessionStats` por tentativa (não a duração total do turno) na janela de 24–48 h; preservar privacidade; deixar explícito quando a amostra for insuficiente.

**Non-Goals:** otimizar stats/timeout, adicionar cache, alterar schema/eventos, exportar logs, correlacionar com conteúdo de conversa ou inventar números a partir de dados ausentes.

## Decisions

- **Fonte única e somente leitura.** Usar somente `run_events` do runlog SQLite em `~/.aurelia/data/runlog.db`, filtrando `phase='session_lifecycle'` e `stats_attempted=1` na janela exata de 24–48 h registrada com timestamps UTC. Nenhum campo de prompt, texto de erro, ID de usuário/chat ou caminho é selecionado; o relatório contém somente agregados.
- **Cálculo verificável.** Extrair por consulta somente `stats_ms`, `stats_ok` e `stats_err` (valores bounded/allowlist) e calcular contagem de tentativas, sucessos, falhas por classe, p50 e p95 por método determinístico (por exemplo, posição ordenada/percentil nearest-rank) e tamanho da amostra. Se não houver eventos ou valores suficientes, registrar “amostra insuficiente” e não estimar.
- **Comando reproduzível.** Estender `docs/OBSERVABILITY.md` com a consulta SQL parametrizada pela janela e o procedimento de agregado somente leitura; registrar a execução em bloco de evidência datado (janela UTC, comando, contagens, percentis) sem dados pessoais. A consulta existente pode ser especializada; não criar script persistente nem migração.
- **Sem alteração de produção.** Nenhum código Go/TS/Rust, config ou schema é alterado nesta change. A otimização (ex.: cache/timeout diferente) só pode ser proposta numa change posterior se a baseline mostrar custo relevante.

## Limites estruturais e invariantes

- Zero mudanças em fontes de produção/testes/gerados; apenas `docs/OBSERVABILITY.md` como artefato operacional e artefatos OpenSpec. A verificação usa a base v0.70.0 (`33234ff`): `quality_diff.py 33234ff` deve reportar nenhum arquivo de produção alterado. A base anterior v0.69.0 (`9c017f0`) incluía 44 arquivos de release já incorporados entre as versões, que não pertencem a esta change; o limite zero permanece.
- Invariantes: agregação não decodifica conteúdo pessoal; janela e consulta são registradas; resultados ausentes nunca viram números; nenhuma escrita no SQLite (usar somente `SELECT`).

## Risks / Trade-offs

- **[Runlog de produção indisponível ou sem retenção suficiente]** → registrar a limitação e o status “amostra insuficiente/medição não executada” com a janela observada, sem fabricar baseline nem alterar a configuração.
- **[Percentil sensível a amostras pequenas]** → reportar p50/p95 junto com N e a distribuição de classes; não concluir otimização com N baixo.
- **[SQLite sem função percentile]** → calcular percentis por ordenação/posição no cliente de linha de comando ou consulta agregada documentada; registrar a definição do percentil usada.