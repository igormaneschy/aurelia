# Design

## Context

Ver proposal.md — Why. Na base `9c017f0`, `internal/telegram/commands.go` tem 2042 linhas e 75 funções/métodos, incluindo `handleCommand` (80 linhas/CCN 26), `statusRunLogSummary` (103/CCN 26), `cmdStatus` (77/CCN 17), `cmdSetModel` (71/CCN 13) e regras `commandRules`. O arquivo agrupa matching/dispatch, reset de sessão, cron, status/usage, memória/continuidade, modelos, perfis/modos, usuários/debug e helpers. O pacote `telegram` já tem testes extensos em `commands_test.go` e arquivos por tema; `handleCommand` recebe `telebot.Context` e é o adaptador entre matching e handlers. Ordem explícita: esta change executa depois de `continuity-correctness` (AUR-107); os eventos, respostas e assinaturas preservados são os da base pós-AUR-107 (incluindo `cmdStatus` com o contexto privado/grupo), não a base `9c017f0` anterior. As métricas estruturais continuam medidas contra `9c017f0`.

## Goals / Non-Goals

**Goals:** dividir `commands.go` em arquivos irmãos por domínio com donos claros; preservar texto/ordem de matching, permissões, erros e efeitos; reduzir hotspots durante a movimentação; manter testes existentes como regressão.

**Non-Goals:** alterar `bot.go`, midware de autorização, `delivery_recovery.go`, `cron_handlers.go`, `cron_menu.go`, serviços de cron/modelos/perfis ou formato de mensagens; criar comandos novos.

## Decisions

- **Arquivos por domínio, mesma package `telegram`.** Manter `commands.go` apenas com ponto de entrada/documentação ou dividir em: `commands_match.go` (regras, normalização, matching e despacho), `commands_session.go` (reset/cancelamento/limpeza), `commands_cron.go` (criar/listar/cancelar e parsing/LLM de cron), `commands_status.go` (status, usage, work status, resumo de runlog e redaction), `commands_memory.go` (memory/continuity/checkpoint), `commands_models.go` (modelos/agentes), `commands_profiles.go` (modo/perfis/timezone), `commands_debug.go` (usuários/forget/debug/formatação de runs). Se um arquivo passar de 500 linhas, subdividir por coesão; não criar helpers de forwarding.
- **Dispatcher fino e preservação de ordem pós-AUR-107.** `handleCommand` continua no arquivo de matching como adaptador; extrair blocos do switch para funções de domínio pequenas (≤60 linhas/CCN 15) sem alterar a ordem das guardas de owner, validação de permissão, chamada de handlers ou `SendTextReplyWithThread`/`SendErrorWithThread`. `commandRules`, `MatchCommand` e as assinaturas/eventos da base pós-`continuity-correctness` permanecem intactos.
- **Hotspots movidos são decompostos junto.** Ao mover `statusRunLogSummary`/`cmdStatus`/`cmdSetModel`, preservar saída e decompor em helpers pequenos (linhas do resumo, redaction, render) para não criar novos REVIEW no quality_diff. Testes existentes em `internal/telegram/*_test.go` cobrem matching, status, memória, modelos, perfis, cron; adicionar testes de contrato do dispatcher e de respostas por domínio antes da movimentação em `internal/telegram/commands_boundaries_test.go` (create).
- **Fronteira de teste.** Todos os arquivos irmãos ficam na mesma package; testes podem chamar métodos existentes sem mudar assinaturas. Verificação: `go test ./internal/telegram -short`, `go test -race ./internal/telegram`, `go vet ./internal/telegram`, `go test ./... -short`.

## Limites estruturais e invariantes

- Pós-separação: `commands.go` ou cada arquivo de domínio ≤500 linhas (meta; nenhum novo arquivo de produção passa de 500 sem justificação), funções novas/extraídas ≤60 linhas/CCN 15; `handleCommand`, `statusRunLogSummary`, `cmdStatus`, `cmdSetModel` ficam ≤60/15 ou têm exceção registrada com plano; `quality_diff.py 9c017f0` em produção Go sem REVIEW novo (testes/gerados excluídos).
- Invariantes: matching determinístico e ordem de regras iguais; mesmas guardas de owner e permissões; mesmas respostas/erros/logs sanitizados; mesmo agendamento/cron/criação/efeitos; assinaturas/eventos preservados são os da base pós-`continuity-correctness`; nenhuma mudança em tipos/configuração.

## Risks / Trade-offs

- **[Movimentação de métodos quebra imports/ciclos]** → todos os arquivos ficam na package `telegram`; mover imports por domínio e rodar `gofmt`/`go test`; não introduzir pacotes novos.
- **[Dup de helpers entre domínios]** → escolher dono único (ex.: status/formatação) e importar dentro da package; não copiar função para evitar acoplamento.
- **[Renomes e quality_diff]** → manter nomes existentes ao mover; quando precisar extrair, criar helper pequeno com teste direto/regressão e verificar que o hotspot original não cresce.