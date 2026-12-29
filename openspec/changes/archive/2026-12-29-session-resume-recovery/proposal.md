## Why

`Bridge.GetSessionStats` devolve `nil, nil` quando o conteúdo do evento está vazio (`internal/bridge/bridge.go:716-717`), com documentação dizendo que retorna nil "sem erro" quando a sessão falta ou o bridge não suporta o comando. Os consumidores tratam qualquer falha como `stats == nil` ou erro genérico e mostram "Não consegui ler o uso da sessão agora. Tente novamente em instantes." Assim, falta de sessão, falha transitória, comando não suportado e resposta malformada ficam indistinguíveis, e a mensagem sugere retry mesmo quando retry não resolve.

Evidência verificada (base `721a1da`):
- `internal/bridge/bridge.go:702-720`: `GetSessionStats`; conteúdo vazio vira `nil, nil` (linhas 716-717); `ev.Type == "error"` vira erro textual (linhas 713-715).
- `cmd/aurelia/tui_command_handler.go:17` (`handleTUIUsage`): chamada em `:31`; `if err != nil || stats == nil` em `:37` retorna a mensagem genérica em `:38`.
- `cmd/aurelia/tui_handler.go:862`: segundo consumidor de `GetSessionStats` (`fillTUIProjectUsage`, função que começa antes da linha).
- `internal/telegram/commands_status.go:118` (`cmdUsage`): chamada em `:132`; erro registrado em `:139` e mensagem genérica ao usuário.
- `internal/pipeline/session_lifecycle.go:331-336`: consumidor no pipeline, recebe `nil` sem motivo.

`internal/tui/view.go:134-137` (tela de erro com "Press Enter to retry") é tratamento genérico de erro do app, não caminho de stats; fica fora desta change.

## What Changes

- `GetSessionStats` retorna erro tipado `SessionStatsError` com `Kind` em `missing`, `unsupported`, `transient` ou `protocol`, preservando a causa. `missing` vem do código estruturado `session_resume_missing` (emitido também pelo `get-session-stats` em `bridge/index.ts`) ou de conteúdo vazio; nunca de texto de erro. Conteúdo vazio deixa de ser sucesso sem stats.
- Retry automático apenas para `transient`, com limite fixo.
- Orientação para `/new` **somente** quando a falha significa que a sessão armazenada não pode ser retomada (kind `missing`). Para `unsupported`, `protocol` e falhas sem recuperação aplicável, a mensagem informa a falha e não recomenda `/new`.
- Nenhum caminho apaga sessão, histórico ou arquivo de sessão.

## Capabilities

### New Capabilities

- `session-recovery-guidance`: orientação ao usuário após falha de estatísticas, restrita a recuperações aplicáveis e sem apagar histórico.

### Modified Capabilities

- `pi-sdk-bridge`: ADDED "Session stats failures are typed and classified".

## Owner e extrações permitidas

- Dono do erro tipado: `internal/bridge` (`bridge.go`, novo `session_stats_error.go`). O código estruturado é emitido por `bridge/index.ts` (`statsFailureEvent`); o bundle embutido (`internal/bridge/bundle.js`, espelhado em `bundle.ts`) é regenerado por `make bridge`.
- Donos das superfícies: `cmd/aurelia` (`tui_command_handler.go`, `tui_handler.go`) para a TUI; `internal/telegram/commands_status.go` (`cmdUsage`) para o Telegram; `internal/pipeline/session_lifecycle.go` para o consumidor do pipeline. A tarefa 1.1 confirma por grep o nome do comando Telegram que chama `cmdUsage`.
- Extração permitida: o helper `SessionStatsMessage` (Kind → texto) fica em `internal/bridge/session_stats_error.go`, pacote que define `Kind` e que TUI e Telegram já importam, sem ciclo e sem módulo novo de UI.

## Invariantes

- `get-session-stats` continua sem cache e com sessão temporária descartada.
- Nenhum erro de stats remove, renomeia ou trunca histórico ou arquivo de sessão.
- `/new` só é recomendado quando a sessão armazenada não pode ser retomada.
- `missing` é decidido pelo código estruturado, nunca pelo texto de erro do bridge.
- Mensagens não expõem caminho completo, segredos ou texto bruto do bridge.

## Non-goals

- Não corrigir a causa raiz do bridge que devolve conteúdo vazio; apenas tipar a falha.
- Não criar comando novo de recuperação.
- Não alterar `internal/tui/view.go`.
- Não alterar o cancelamento assíncrono já especificado em `pi-sdk-bridge`.

## Impact

- Código: `internal/bridge` (`bridge.go`, `session_stats_error.go`), `bridge/index.ts` e o bundle embutido, `cmd/aurelia`, `internal/telegram` (somente `commands_status.go`), `internal/pipeline` (consumidor).
- Usuário: mensagens de erro de uso/estatísticas distinguem retry de `/new`.