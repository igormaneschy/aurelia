## Context

Ver `proposal.md` para a motivação. O caminho interativo monta o request em `internal/pipeline/pipeline.go` e resolve o contexto de segurança em `bridge.BuildSecurityContext` (`internal/bridge/security.go`), que aplica o perfil e concede extension tools via `security.GrantExtensionTools`. O cron monta o request à mão em `BridgeCronRuntime.prepareJobRequest` (`internal/cron/runtime.go`), não chama `BuildSecurityContext` nem `GrantExtensionTools`, e `constrainCronTools` (`internal/cron/approval_tools.go`) nega `mcp` e `mcpScript`.

A aprovação é vinculada por dois hashes: definição do job (`approvalFingerprint`) e request efetivo (`approvalRequestFingerprint`), com claim transacional em `claimApprovedDispatch`. O schema não tem tabela de migração; o único estado de versão são os `Version: 1` dos fingerprints.

O adapter MCP instalado é 7.0.1. Ele não registra mais o nome `mcpScript`; a superfície de script viva é `mcp__script__*`. O proxy `mcp` aceita `tool`, `args`, `connect`, `describe`, `instructions`, `search`, `server`, `action`, `url`, `target`, `cancelTask`. Ações mutáveis: `install`, `auth-start`, `auth-complete`, `save-script`; `cancelTask` também muda estado.

## Goals / Non-Goals

**Goals:**

- Fazer o cron usar o mesmo envelope de perfis e extension tools do chat.
- Permitir MCP por servidor, com grant explícito e revisão legível.
- Vincular a aprovação ao hash da configuração MCP e invalidar quando ela mudar.
- Bloquear no bridge qualquer chamada MCP fora do grant, sem depender só da allowlist do SDK.
- Invalidar aprovações antigas de forma determinística e testável.

**Non-Goals:**

- Sessão contínua (`Resume`/`Continue`), fallback de provider, compaction e long-session do pipeline; ficam para fases seguintes.
- Scripts MCP (`mcp__script__*`): continuam bloqueados nesta fase.
- Allowlist por tool dentro de um servidor; o grant é por servidor.
- Sandbox de SO ou isolamento contra código same-UID; o escopo de confiança local permanece o documentado.
- Expor segredos do `mcp.json` na revisão ou em logs.

## Decisions

1. **Grant por servidor, não por tool.** O job guarda `mcp_servers` (lista de nomes; `["*"]` para todos). O review mostra os nomes resolvidos e o hash da configuração. Alternativa rejeitada: liberar o proxy `mcp` sem lista, que tornaria a aprovação um cheque em branco.
2. **Hash da configuração dos servidores permitidos.** O runtime lê `mcp.json` (path `$PI_CODING_AGENT_DIR/mcp.json`, default `~/.aurelia/pi-agent/mcp.json`), normaliza os entries selecionados e calcula SHA-256. O hash entra no `SecurityContext` e, portanto, no `approvalRequestFingerprint`. Mudou o entry, mudou o hash, a aprovação deixa de valer. Alternativa rejeitada: hashear o arquivo inteiro, que invalidaria jobs por mudanças em servidores não permitidos; e não hashear, que permitiria drift silencioso.
3. **Enforcement no bridge, antes do bypass privileged.** `evaluateToolPolicy` ganha um bloco para `request_source === "cron"` que roda antes do early return de `privileged`. O bloco exige `server` permitido para `mcp`, bloqueia `action`, `cancelTask`, chamadas sem servidor e tools `mcp__*`. Alternativa rejeitada: confiar só na allowlist do PI SDK, que não distingue qual servidor o proxy vai chamar.
4. **Reuso de `BuildSecurityContext`.** O cron passa a chamar o mesmo builder do chat e depois aplica o grant específico: adiciona `mcp` ao allowlist quando há servidores, remove `mcpScript` (nome morto) e remove memory-admin sem opt-in. Alternativa rejeitada: manter a lógica duplicada, que já divergiu do chat.
5. **Memory admin opt-in.** `allow_memory_admin` só tem efeito com perfil `privileged`; sem o opt-in, as tools admin são removidas e negadas. Alternativa rejeitada: herdar do perfil, que daria a um job autônomo poder de apagar/consolidar memória sem revisão específica.
6. **Scripts bloqueados.** `mcpScript` não existe no adapter 7.0.1; `mcp__script__*` não entra no allowlist do cron. Nesta fase não há campo de opt-in de script. Alternativa rejeitada: adicionar um campo que não teria efeito até uma fase futura.
7. **Invalidação em duas camadas.** Bump de `Version` nos dois fingerprints (definição e request) torna os hashes antigos impossíveis de casar. Uma migração one-shot (`cron_schema_migrations` versão 1) apaga as linhas de aprovação antigas para o `/cron list` não mostrar "revisão registrada" obsoleta. Alternativa rejeitada: só o bump criptográfico, que deixa linhas inertes visíveis e confunde a operação.
8. **Storage simples.** `mcp_servers` é JSON em `TEXT NOT NULL DEFAULT '[]'`; `allow_memory_admin` é `INTEGER NOT NULL DEFAULT 0`. Não há precedente de JSON no `cron_jobs`, então o encode/decode fica em helpers testados. Os triggers de definição/revisão precisam ser recriados com as novas colunas, porque `CREATE TRIGGER IF NOT EXISTS` não atualiza um trigger existente.

## Risks / Trade-offs

- [Aprovar um servidor aprova todas as tools dele] → O review informa isso; o hash vincula a configuração do servidor, não o catálogo de tools. Mudanças de catálogo ficam cobertas pela confiança no servidor e pelo runlog.
- [Prompt injection via conteúdo MCP/web] → O job continua autônomo; o review avisa, o bridge bloqueia ações mutáveis e o ai-jail segue como proteção parcial. Não é um sandbox.
- [Aprovações antigas invalidadas] → É intencional e **BREAKING**; todos os jobs voltam a pendente e precisam de nova revisão.
- [Servidor MCP fora do ar ou metadata expirada] → O job falha, não há retry após dispatch; jobs recorrentes tentam no próximo agendamento. O review e o runlog tornam a falha visível.
- [Config drift em servidor não permitido] → O hash cobre só os servidores permitidos; mudanças em outros servidores não invalidam o job.
- [Migração one-shot] → A tabela de versão evita apagar aprovações a cada restart. O `DELETE` dispara o trigger de revisão e invalida tokens pendentes, o que é inofensivo (novos tokens são emitidos no próximo review).

## Migration Plan

1. Adicionar as colunas `mcp_servers` e `allow_memory_admin` em `cron_jobs` (CREATE e ALTER).
2. Recriar os triggers de definição/revisão com as novas colunas no `UPDATE OF`.
3. Criar `cron_schema_migrations` e aplicar a versão 1: `DELETE FROM cron_job_approvals` + `DELETE FROM cron_job_dispatch_claims`.
4. Bump `Version: 1 → 2` em `approvalFingerprint` e `approvalRequestFingerprint`.
5. Deploy; todos os jobs aparecem pendentes e exigem `/cron review`.
6. Rollback: o binário anterior ignora as colunas novas, mas as aprovações já foram apagadas; os jobs continuam pendentes e precisam de revisão também no binário anterior. Nenhum dado de job é perdido.

## Open Questions

Nenhuma que altere o desenho. A inclusão de nomes de tools em cache no texto de revisão pode ser decidida depois, sem mudar o contrato.
