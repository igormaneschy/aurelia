# Proposal

## Why

Na base v0.70.8 (`4bbe4e3`), `handleQuery` em `bridge/index.ts` tem 592 linhas e CCN 65 (Lizard), concentrando aquisição de sessão, assinatura de eventos, health/stall, segurança, prompt, métricas e emissão terminal. A função é o maior ponto de edição do bridge; a decomposição deve preservar totalmente o protocolo NDJSON, o PI SDK externo e o banner de build que garantem extensões funcionais.

## What Changes

- Extrair responsabilidades de `handleQuery` para módulos TypeScript coesos (orquestração da query, ciclo da sessão/ownership, assinatura/eventos de saúde e resultado/telemetria), deixando a entrada apenas como coordenação fina.
- Preservar o protocolo de comandos/eventos, validação de request, estado de sessões por chat, cancelamento, follow-up/steer e comportamento de erros.
- Manter o build esbuild com `--external:@earendil-works/*` e o banner `createRequire`, além da sincronização dos artefatos gerados e do fallback de código embutido.
- Adicionar testes de regressão/comportamento antes da extração e medir redução estrutural contra `4bbe4e3`.

## Capabilities

### New Capabilities

### Modified Capabilities

- `pi-sdk-bridge`: decomposição da query preserva protocolo, carregamento de extensões e contrato de build do bridge.

## Impact

`bridge/index.ts`, novos módulos TS em `bridge/`, testes `bridge/*.test.ts`, `bridge/package.json` apenas se o build precisar incluir os módulos, e artefatos gerados/sincronizados em `internal/bridge`. Sem mudança de protocolo, dependências do PI SDK ou comportamento externo.