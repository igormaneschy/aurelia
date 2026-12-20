# Design

## Context

Ver proposal.md — Why. `rememberContinuityBeforeTurn` em `internal/telegram/continuity_notice.go` chama `memorycontext.ReadHandoffConfirmation`, que lê o começo do JSONL da sessão com limite de 64 entradas/1 MiB (`continuity.go`). `continuityStatusLine` e `/status` também podem chamar `ResolveContinuity`/`ReadHandoffConfirmation`, mas o caminho pré-turno é o custo recorrente a medir. Não existe telemetria agregada desse scan; adicionar cache antes de medir poderia ocultar evidência de handoff novo ou stale.

## Goals / Non-Goals

**Goals:** medir custo real do scan pré-turno com agregados sem conteúdo; registrar janela/amostra e decidir com evidência; preservar limites, somente leitura e estados de continuidade.

**Non-Goals:** implementar cache ou otimização sem evidência; persistir caminhos/conteúdo de sessão; alterar 64/1 MiB, a leitura do arquivo ou o consumo de handoff; mudar o protocolo de continuidade.

## Decisions

- **Medição mínima e segura.** Adicionar/estender observabilidade do scan para registrar somente agregados numéricos/estado por janela (duração em ms, bytes lidos, entradas lidas, flag de truncamento, resultado confirmado/ausente/unknown, contagem de erros), sem identificar chat/user/sessão nem incluir conteúdo. Preferir um contador em memória/log estruturado sem dados pessoais e consulta agregada; se a instrumentação existente não permitir isso, registrar a limitação antes de escrever código novo.
- **Amostra antes de decisão.** Definir janela de observação (24–48 h ou número mínimo de scans documentado), coletar a amostra e registrar resultado em `docs/OBSERVABILITY.md` com comando/consulta reproduzível. A decisão só autoriza otimização se latência/taxa de truncamento/volume mostrarem custo relevante; caso contrário, manter o código atual e registrar “sem evidência para otimizar”.
- **Limites e read-only preservados.** `ReadHandoffConfirmation` continua a abrir somente leitura, limitar 64 entradas/1 MiB e devolver inconclusivo quando truncado. Nenhum resultado de scan é cacheado; se uma otimização futura for aprovada, deverá provar que evidência nova/stale e resets continuam corretos.
- **Donos e testes.** `internal/memorycontext` é dono da leitura/limites e da medição de baixo nível; `internal/telegram` é dono do momento pré-turno e não deve duplicar o scan; a coleta fica na documentação operacional. Testes unitários em `internal/memorycontext/scope_test.go`/`continuity_test.go` cobrem que o scan não escreve/consome/cacheia, respeita 64/1 MiB e reporta agregados sem conteúdo; teste de regressão do aviso permanece em `internal/telegram/continuity_notice_test.go`. Comandos: `go test ./internal/memorycontext ./internal/telegram` e validação manual da consulta somente leitura.

## Limites estruturais e invariantes

- `ReadHandoffConfirmation` (120/37) pode ser decomposta para não crescer; novas helpers ≤60/15; sem novo campo persistido ou arquivo de cache. `quality_diff.py 9c017f0` sem REVIEW novo em produção; testes/gerados excluídos.
- Invariantes: leitura somente leitura; zero path/conteúdo em telemetria; nenhum cache introduzido; resultado confirmed/none/unknown não muda por causa da medição; janela truncada não confirma.

## Risks / Trade-offs

- **[Custo de instrumentar antes de medir]** → instrumentação deve ser limitada e barata (contadores/agregados no caminho existente); se não houver amostra confiável, documentar limitação e não otimizar.
- **[Privacidade]** → mesmo duração/bytes podem ser sensíveis se ligados a sessão; agregar sem IDs e não logar conteúdo/caminhos.
- **[Amostra sem tráfego suficiente]** → declarar amostra insuficiente; não inferir custo nem justificar cache com dados escassos.