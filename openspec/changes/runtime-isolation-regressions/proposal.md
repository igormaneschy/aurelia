# Proposal

## Why

Achados da auditoria v0.72.1 ([relatório](../../../.specs/project/REVIEW_2026_12_v0.72.1.md)) e um achado observado no serviço ao vivo (v0.73.3), com duas rodadas de revisão independente:

- **AUD-06 (aliasing de slice): reproduzido.** `appendUniqueTools` escrevia no array do perfil. Corrida de dados; sem lista de negações errada observada.
- **AUD-09 (slog.Any e valores não textuais): reproduzido.** A redação por valor deixava vazar tokens em chaves, nomes de grupo, textos de erro de marshal e escapes na linha. Desenho corrigido: redação da linha final.
- **Cron (novo, mesma classe de AUD-06):** `removeToolNames` e `appendToolNames` escreviam na lista de negações do agente quando havia capacidade livre (endurecimento; nenhuma corrupção de produção observada). Reproduzido com testes determinísticos. Negação perdida não é alcançável com as listas atuais do agente. Endurecimento, não corrupção de produção.
- **Sessão em logs do bridge (aprovado):** `query start` e `session not found` imprimiam o caminho completo do arquivo de sessão. Reproduzido.

Cada trilha seguiu a regra de reproduzir antes de mudar a produção.

## What Changes

- **AUD-06:** `appendUniqueTools` copia a lista antes de anexar.
- **Cron:** `removeToolNames` e `appendToolNames` devolvem listas novas.
- **AUD-09:** `redactingWriter` redige a linha final em `initLogger`; `redact.LogLine` mascara escapes só para a busca; `redactingHandler` volta ao conteúdo de `origin/main`.
- **Sessão em logs:** `redactedLog` aplica o basename; regex de chave opcional.
- **Fora de escopo:** AUD-07; `sessionFilePathRE` em Go (follow-up); mudança de protocolo; deploy; versão; CHANGELOG.

- **Bridge (rodada 5):** `sessionToolAllowlist` envia lista vazia quando o contexto de segurança está habilitado e nada foi concedido; observe com cwd deixa de receber Bash, Write e web.
- **Cron web (rodada 5):** `applyCronCapabilityGrant` nega `WebToolNames` quando `WebFetch` não está concedido; o cartão mostra a linha `Rede:` com as ferramentas web de fato disponíveis.
- **Documentação (rodada 5):** `docs/CRON_APPROVAL.md` e os textos de design, tarefas e spec de observabilidade.

## Capabilities

### New Capabilities

- `pipeline-chat-scope-isolation`: o escopo de chat não grava na lista de ferramentas do perfil.
- `observability-log-redaction`: nenhum token em texto puro na linha final.
- `cron-grant-isolation`: a concessão de cron não grava nas listas do agente.
- `bridge-empty-tool-allowlist`: contexto de segurança habilitado sem ferramenta concedida recebe lista vazia, não defaults do SDK.
- `bridge-session-log-paths`: linhas de log do bridge mostram só o nome do arquivo de sessão.

### Modified Capabilities

Nenhuma.

## Impact

- `internal/pipeline/pipeline.go`, `chat_scope_alias_test.go`.
- `internal/cron/approval_tools.go`, `approval_tools_alias_test.go` (novo).
- `internal/observability/logger.go`, `redacting_writer.go` (novo), `logger_redaction_test.go` (novo), `redacting_writer_test.go` (novo), `redacting_handler.go` (de volta ao origin).
- `internal/redact/redact.go` (`LogLine`) e `redact_test.go`.
- `bridge/index.ts` (`redactedLog`, regex), `bridge/query.ts` (export), `bridge/session-lifecycle.test.ts`. Bundle regenerado nas rodadas anteriores; esta rodada não mudou o bridge de produção.
- Sem mudança de protocolo, CI, NAS ou memória.
