## Why

O cron foi deliberadamente restringido a tools built-in e web porque a aprovação humana não conseguia enumerar a superfície dinâmica do MCP. Isso impede trabalho agendado que depende dos mesmos conectores do chat (por exemplo NotebookLM, vault e ai-memory). Esta change libera a paridade de ferramentas com o chat, mas mantém a aprovação significativa: o grant passa a incluir a lista explícita de servidores MCP, o hash da configuração desses servidores e o opt-in de memory admin.

## What Changes

- O cron passa a usar o mesmo builder de segurança do chat (`bridge.BuildSecurityContext`), deixando de duplicar a resolução de perfil e recebendo as extension tools do perfil (ai-memory read/write).
- Novo campo `mcp_servers` por job, vazio por default. O proxy `mcp` só entra no allowlist quando a lista não está vazia; toda chamada `mcp` do cron precisa nomear um servidor permitido. Ações mutáveis do gateway (install, auth-start/auth-complete, save-script, cancelTask) ficam bloqueadas para cron.
- Scripts MCP continuam bloqueados no cron. O adapter instalado (7.0.1) removeu o nome `mcpScript`; a superfície viva é `mcp__script__*`, que não entra no allowlist do cron nesta fase.
- `allow_memory_admin` opt-in, efetivo somente com o perfil `privileged`; tools destrutivas/de bulk de memória não são herdadas automaticamente.
- A revisão passa a exibir servidores MCP permitidos, memory admin e o hash da configuração MCP. O fingerprint do request v2 inclui esses dados.
- Mudanças nos entries dos servidores permitidos no `mcp.json` invalidam a aprovação. Um bump de versão do fingerprint e uma migração one-shot invalidam todas as aprovações existentes e exigem nova revisão.
- **BREAKING**: jobs já aprovados voltam ao estado pendente de revisão após a migração.
- CLI e agentes agendados aceitam `mcp_servers` e `allow_memory_admin`; a revisão no Telegram os exibe. Jobs sem `mcp_servers` continuam sem acesso a MCP.

## Capabilities

### New Capabilities

Nenhuma.

### Modified Capabilities

- `cron-execution-authorization`: a aprovação vincula a allowlist de servidores MCP, o hash da configuração MCP e o opt-in de memory admin; aprovações antigas são invalidadas.
- `cron-runtime-resilience`: o request de cron usa os mesmos perfis e extension tools do chat, aplica a allowlist MCP por servidor, bloqueia ações mutáveis e falha fechado quando a configuração não pode ser verificada.

## Impact

`internal/cron/runtime.go`, `approval_tools.go`, `approval_request.go`, `approval_fingerprint.go`, `approval_review.go`, `types.go`, schema/store de jobs e triggers de aprovação, `cmd/aurelia/cron_cli.go`, `cmd/aurelia/app.go`, `internal/telegram/cron_approval.go` e `cron_handlers.go`, `internal/bridge/protocol.go`, `security.go`, `bridge/index.ts` (bundle embutido), `docs/CRON_APPROVAL.md` e testes. A migração invalida aprovações existentes; nenhum segredo do `mcp.json` é exposto na revisão.
