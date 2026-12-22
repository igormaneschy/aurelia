# Design

## Context

Ver proposal.md — Why. Na base `4bbe4e3` (v0.70.8), `bridge/index.ts` tem 4310 linhas e `handleQuery` 592 linhas/CCN 65 (Lizard); o arquivo tem 251 funções, das quais 14 excedem os limites de 60 linhas/CCN 15. A função orquestra ownership de chat, criação/bind de sessão PI, assinatura persistente de eventos, timer de health/stall, hook de segurança, envio de prompt, detecção de erro do SDK, emissão de resultado/métricas e cleanup/cancelamento. O arquivo compartilha registries/helpers (chat sessions/owners, activeRequests, emit, redaction, telemetry). O build esbuild depende de `--external:@earendil-works/*` e do banner `createRequire`; o arquivo `internal/bridge/bundle.ts` é cópia de `index.ts` e o `bundle.js` precisa ficar sincronizado.

## Goals / Non-Goals

**Goals:** extrair responsabilidades de `handleQuery` em módulos coesos com dependências explícitas; preservar protocolo, eventos, sessões, cancelamento, follow-up/steer e build externo/banner; reduzir `handleQuery` a coordenação mensurável.

**Non-Goals:** mudar formato de Request/OutEvent, validação de comandos, política de segurança, carregamento de extensões PI, dependências, bundler, ou comportamento de compactação/rotate/follow-up.

## Decisions

- **Módulos por responsabilidade com coordenação fina.** Extrair para `bridge/query.ts` (orquestração e estado local do pedido), `bridge/query-session.ts` (claim/ownership, criação e bind de sessão, tools de extensão, publicação/limpeza de chat session, hook de segurança), `bridge/query-events.ts` (assinatura de eventos SDK, health/stall/compaction, tradução para OutEvent e telemetria) e `bridge/query-result.ts` (prompt/imagens, detecção de erro PI, resultado/erro terminal, métricas e idle timer). `index.ts` continua entrypoint, dono dos registries compartilhados, validação e dispatch; `handleQuery` apenas cria o contexto do pedido e delega, sem regra de domínio.
- **Dependências explícitas para evitar ciclos.** OS módulos recebem um contexto estreito com callbacks/estado fornecidos por `index.ts` (ou um módulo `session-registry.ts` extraído apenas se necessário); estado mutável compartilhado continua detido pelo dono atual, sem duplicar registries globais. Evitar import circular: `index.ts → query.ts → query-*.ts`, com tipos em módulo de contrato quando necessário.
- **Protocolo e build intocados.** `validateBridgeRequest`, comandos permitidos, schema OutEvent e testes de política/telemetria permanecem; `package.json` build mantém exatamente `--external:@earendil-works/*` e `--banner:js`. Se novos módulos TS fizerem parte do fallback embutido, ajustar a cópia/embutimento (`Makefile`/`internal/bridge/embed.go`/`setup.go`/`setup_test.go`) para embutir todos os módulos preservando o contrato de fonte/bundle sincronizados; nunca remover external/banner.
- **Testes antes de extrair.** Reutilizar `bridge/policy.test.ts`, `session.test.ts`, `long-session-telemetry.test.ts`, `execution-metrics.test.ts` e adicionar teste de integração/contrato em `bridge/query.test.ts` (registrado no script de teste) para query com mock PI/eventos: sequência de eventos, cancelamento, follow-up/steer, erro de SDK e métricas. Verificação: `cd bridge && npm test && npm run typecheck && npm run build`, cópia/sincronização `make bridge`, `go test ./internal/bridge -short`.
- **Fallback.** Manter caminho de fonte embutida funcionando: se `internal/bridge/bundle.ts` continuar sendo um único arquivo gerado a partir de `index.ts`, todos os módulos importados precisam ser embutidos/materializados ou o build do fallback precisa incluí-los; teste Go existente de sincronização deve continuar a provar que fonte e bundles correspondem.

## Limites estruturais e invariantes

- `handleQuery` ≤60 linhas/CCN 15; novas funções de produção ≤60/15; novos módulos de produção ≤500 linhas (dividir mais se necessário); `index.ts` reduz e não cresce; `evaluateToolPolicy`, `handleRequest`, `handleCompactSession`, `handleRotateSession` não crescem injustificadamente.
- `quality_diff.py 4bbe4e3` sobre TS/Go de produção sem REVIEW novo; `bridge/*.test.ts` e artefatos gerados/sincronizados (`bridge/bundle.js`, `internal/bridge/bundle.js`, `internal/bridge/bundle.ts`) ficam separados do orçamento de produção, mas a sincronização/CI continua obrigatória.
- Invariantes: mesmo protocolo e terminal único; mesma correlação request_id/chat/run; cancelamento não duplica; PI SDK permanece externo; banner createRequire preservado; extensões carregam.

## Risks / Trade-offs

- **[Ciclos de importação entre módulos e registries]** → contexto/deps explícitas e módulos de contrato; se necessário extrair registry de sessões como dono único, não duplicar mapas.
- **[Fallback embutido quebrar com múltiplos .ts]** → testar explicitamente build a partir do código embutido e sincronização; se a complexidade de embutir múltiplos arquivos for alta, considerar manter um único arquivo de fallback gerado pelo build em vez de copiar apenas `index.ts`.
- **[Renomes vistos como novos por quality_diff]** → extrair funções já pequenas e decompor blocos grandes com testes de comportamento; registrar exceções somente para UI/gerados.