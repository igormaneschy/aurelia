## Why

Um job de cron com MCP hoje recebe o servidor inteiro: `mcp_servers` guarda só nomes de servidor, e a política do bridge confere apenas o campo `server` da chamada (`bridge/index.ts:2165-2220`). O piloto de agenda precisa de três leituras de calendário de um servidor que também tem escrita. O filtro `includeTools` do adaptador não funciona com o `mcp.json` do PI (`openspec/changes/proactive-alerts/design.md`, item 1). Por isso o Aurelia aplica a lista de ferramentas ele mesmo, vinculada à aprovação.

## What Changes

- Um grant pode nomear uma ferramenta: `<servidor>/<ferramenta>`, repetível. `<servidor>` sem barra mantém o significado atual.
- Mesma coluna `mcp_servers`, sem migração de banco.
- O bridge permite só chamadas exatas de `mcp` para o servidor e a ferramenta concedidos; toda outra forma é bloqueada.
- Grants inválidos ou conflitantes são recusados na criação e na aprovação.
- O cartão de revisão mostra uma linha por ferramenta; o prompt do job lista as ferramentas permitidas.
- Proposta, a confirmar por Igor: jobs com grant por ferramenta rodam só com `mcp`, sem ferramentas nativas nem de memória.

## Non-goals

- Filtro no adaptador (`includeTools`, `mcp-adapter.json`).
- Restrição por argumento, por exemplo calendário `primary` (fica no prompt, não é aplicada).
- Mudança no conteúdo do fingerprint de grants de servidor inteiro.

## Impact

- Go: `internal/cron` (parse, validação, prompt), `internal/telegram` (flags e cartão), `internal/bridge` (campo novo no contexto de segurança).
- Bridge: nova política em `bridge/cron-mcp-policy.ts`; `bridge/index.ts` passa a chamá-la.
- Depende de v0.73.5 para as utilitárias web por perfil.
- Tamanho estimado: ~200 linhas de produção (detalhe em `design.md`).
