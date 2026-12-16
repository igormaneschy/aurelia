# Design

## Context

Ver proposal.md — Why. Em `internal/cron/runtime.go` (636 linhas), `prepareJobRequest` (226 linhas/CCN 39) monta persona, agente, instruções de cron, MCP e depois chama `loadGlobalMemory` (39 linhas/CCN 12), que lê `MEMORY.md` e todos os `.md` de `memoryDir`. `memoryDir` vem de `resolver.Memory()` e é usado também por `setupPersona` para `OWNER_PLAYBOOK.md`/`LESSONS_LEARNED.md`; a persona canónica já injeta playbook e lições intencionais antes do cron runtime. Chamadores de `NewBridgeCronRuntime` incluem `cmd/aurelia/app.go` e testes.

## Goals / Non-Goals

**Goals:** remover a leitura de memória durável legada do prompt de cron; manter persona/playbook intencional e arquivos; atualizar assinatura/chamadores sem código morto.

**Non-Goals:** apagar/migrar arquivos, mudar `memoryDir` do serviço de persona, alterar autorização/aprovação, scheduler, liveness ou tools de memória via ai-memory.

## Decisions

- **Remover a injeção no dono correto.** O `BridgeCronRuntime` deixa de chamar `loadGlobalMemory` ao montar `sections`; persona e `agent.Prompt`, instruções de cron e MCP permanecem na mesma ordem. A leitura de memória durável é responsabilidade do PI/ai-memory via tools, não do prompt do executor de cron.
- **Eliminar o campo/parâmetro morto.** Remover `memoryDir` de `BridgeCronRuntime` e de `NewBridgeCronRuntime`, mantendo `setupPersona` e `resolver.Memory()` em `cmd/aurelia/app.go` para identidade/playbook. Atualizar todas as chamadas de produção e testes; nenhum arquivo é apagado/movido.
- **Teste de regressão antes da remoção.** Teste em `internal/cron/runtime_test.go` cria diretório temporário com `MEMORY.md`, `other.md`, `OWNER_PLAYBOOK.md` e `LESSONS_LEARNED.md`, usa persona fake contendo conteúdo do playbook e afirma: prompt não contém conteúdo de `MEMORY.md`/`.md` duráveis; persona/playbook passa; arquivos continuam existindo com bytes iguais.
- **Cobertura de chamadores.** Ajustar `cmd/aurelia/app.go` e helpers de testes de cron; não tocar no conteúdo de `OWNER_PLAYBOOK`/`LESSONS_LEARNED` nem no diretório.

## Limites estruturais e invariantes

- `internal/cron/runtime.go` não cresce; `prepareJobRequest` não aumenta linhas/CCN e o loader/helper `cap8k` sem chamadas é removido (se `cap8k` tiver outro chamador, manter somente o usado). Novas funções, se houver, ≤60 linhas/CCN 15.
- Invariante: nenhum caminho do runtime de cron lê `MEMORY.md` ou `.md` duráveis; persona canónica continua a receber o diretório e playbook; arquivos permanecem intactos.
- `quality_diff.py 9c017f0` sem REVIEW de produção; testes e fixtures temporários fora da contagem de produção.

## Risks / Trade-offs

- **[Persona não inclui playbook em algum modo]** → o teste usa persona fake e valida que o conteúdo intencional continua a chegar pelo construtor; não reintroduzir leitura de arquivos no cron como fallback.
- **[Chamadores externos do construtor]** → grep de `NewBridgeCronRuntime(` cobre produção e testes; a mudança de assinatura é interna ao repositório e deve compilar em todos os pacotes.
- **[Expectativa de continuidade em cron]** → jobs que precisam de memória usam tools/ai-memory do perfil, coerente com o contrato de fonte durável única; não há fallback silencioso para arquivos locais.