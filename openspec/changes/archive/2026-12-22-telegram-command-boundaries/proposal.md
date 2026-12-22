# Proposal

## Why

`internal/telegram/commands.go` tem 2042 linhas na base v0.69.0 (`9c017f0`) e concentra matching, dispatch, sessão, cron, status/uso, memória/continuidade, modelos, perfis/modos e debug. O tamanho dificulta localizar donos e revisar mudanças de comando; a separação é estrutural e não deve alterar respostas, permissões ou comandos reconhecidos. A implementação ocorre depois de `continuity-correctness` (AUR-107): devem ser preservadas as assinaturas e eventos da base pós-AUR-107 (incluindo o escopo de `/status` em DM/grupo), não a base anterior.

## What Changes

- Separar `commands.go` em arquivos irmãos por domínio (matching/dispatch, sessão/reset, cron, status/uso, memória/continuidade, modelos/perfis/modos, usuários/debug), mantendo métodos, eventos e assinaturas da base pós-`continuity-correctness` usados por testes e chamadores.
- Reduzir hotspots durante a movimentação (dispatcher e formatadores grandes) sem mudar texto, ordem de verificação, autorização ou erros observáveis.
- Cobrir matching/dispatch e domínios extraídos com testes de regressão antes e depois da movimentação.
- Não alterar `bot.go`, handlers de cron, delivery, setup de Telegram ou formato de mensagens.

## Capabilities

### New Capabilities

- `telegram-command-dispatch`: contrato observável de reconhecimento e despacho de comandos do Telegram preservado pela separação por domínio.

## Impact

`internal/telegram/commands.go` e novos arquivos `internal/telegram/commands_*.go`, testes em `internal/telegram/*_test.go`, ajustes mínimos de imports/visibilidade dentro do pacote `telegram`. Depende de `continuity-correctness` (AUR-107) concluída antes da separação. Nenhuma mudança de comportamento ou dependência externa.