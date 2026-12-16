# Proposal

## Why

AUR-104, AUR-105, AUR-106 e AUR-107 · achados estáticos da auditoria aprovada em continuidade e superfícies:

- AUR-104: `ReadHandoffConfirmation` compara candidatos com um `firstAssistantOrder` global, não com o ramo ativo; além disso, uma janela de 64 entradas/1 MiB truncada pode devolver confirmação quando a evidência ainda é inconclusiva.
- AUR-105: no Telegram, o snapshot `before` é único por conversa e pode ser sobrescrito por turnos concorrentes, fazendo um turno antigo herdar ou negar a evidência de outro.
- AUR-106: no Rune, caches/estado derivados do daemon sobrevivem à reconexão, eventos obsoletos podem atingir uma execução/edição nova e cancelamento/falha precisam continuar correlacionados à execução e ao item certo.
- AUR-107 (P3): `/status` em DM não resolve `DefaultCWD` como `/memory`, enquanto grupo/tópico não devem herdar esse padrão.

## What Changes

- Corrigir a leitura de evidência de handoff para avaliar o ramo ativo e retornar `unknown` quando a janela truncada for inconclusiva.
- Tornar o snapshot pré-turno do Telegram parte do turno, identificado por geração, para isolar turnos concorrentes.
- Invalidar caches/estado derivados do daemon na reconexão do Rune e descartar eventos de geração/execução obsoletas, preservando cancelamento e falha apenas do item correspondente.
- Alinhar `/status` ao mesmo resolvedor de CWD de `/memory` em DM, sem aplicar `DefaultCWD` em grupo/tópico.
- Cobrir cada correção com testes de regressão e comandos reais dos pacotes afetados.

## Capabilities

### New Capabilities

### Modified Capabilities

- `ai-memory-context`: evidência de retomada no ramo ativo, snapshots por turno e escopo consistente de `/status`/`/memory`.
- `desktop-session-parity`: reconexão do Rune sem caches obsoletos e correlação estrita de eventos, cancelamento e falha.

## Impact

`internal/memorycontext/continuity.go`, `internal/telegram/continuity_notice.go`, `internal/telegram/commands.go`, `internal/telegram/pipeline.go`, `internal/telegram/bot_middleware.go`, `internal/pipeline/service.go`, `internal/pipeline/turn_lifecycle.go`, `desktop-rune/src/main.rs` e `desktop-rune/src/bridge.rs`. Testes reais em `internal/memorycontext/scope_test.go`, `internal/telegram/continuity_notice_test.go`, `internal/telegram/continuity_test.go`, `internal/telegram/commands_test.go`, `internal/telegram/project_binding_test.go`, testes de `internal/pipeline` para o callback de turno e testes Rust em `desktop-rune`. Não altera o protocolo IPC nem a extensão ai-memory.