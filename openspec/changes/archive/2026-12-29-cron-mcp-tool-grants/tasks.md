# Tasks — cron-mcp-tool-grants

Estado: implementada localmente em `feature/cron-mcp-tool-grants` (sem push, sem deploy). Evidência e resíduos no relatório da implementação.

## 1. Política e grant (depois de v0.73.5)

- [x] 1.1 Criar `bridge/cron-mcp-policy.ts` com `evaluateCronMCPCall` e tabela de testes (D3, D4, desvios) — Verify: `npx tsx --test bridge/cron-mcp-policy.test.ts`.
  - Evidência: bridge/cron-mcp-policy.test.ts (43 casos)
- [x] 1.2 Trocar o bloco de `evaluateCronMCPPolicy` (`bridge/index.ts:2165-2220`) pela chamada nova — Verify: testes existentes de política continuam verdes.
  - Evidência: bridge/index.ts evaluateCronMCPPolicy usa gateToolGrantedCall
- [x] 1.3 Campo `allowed_mcp_tools` no contexto de segurança (Go e bridge), omitido quando vazio — Verify: `go test ./internal/cron -run Fingerprint`.
  - Evidência: internal/bridge/protocol.go AllowedMCPTools, omitempty

## 2. Parse, validação e fingerprint

- [x] 2.1 Parse `servidor/ferramenta` e conflitos de D5 em `internal/cron/mcp_servers.go` — Verify: teste de tabela com cada linha de D5.
  - Evidência: internal/cron/mcp_tool_grants_test.go TestNormalizeMCPServers*
- [x] 2.2 Regressão: hash da definição de grant só de servidor igual ao gravado antes da mudança — Verify: `go test ./internal/cron -run TestApprovalFingerprintPlainGrantStable`.
  - Evidência: TestPlainGrantFingerprintsAreUnchanged (golden de stable/0.73.5)
- [x] 2.3 Flags `--mcp-server servidor/ferramenta` em `internal/telegram/cron_handlers.go` e uso em `cronUsage` — Verify: teste do parser de flags.
  - Evidência: internal/telegram/cron_handlers.go e cron_menu.go, cmd/aurelia/cron_cli.go

## 3. Cartão e prompt

- [x] 3.1 Uma linha por ferramenta no cartão (`cron_approval.go:42-44`); texto fixo de `:50` atualizado — Verify: teste do texto do cartão.
  - Evidência: internal/telegram/cron_approval_tools_test.go
- [x] 3.2 Prompt lista ferramentas permitidas (`runtime.go:538-548`) — Verify: teste de `buildMCPInstructions`.
  - Evidência: TestToolGrantInstructionsNameExactTools

- [x] 3.3 Cartões de aprovação (resposta de criação, cartão enviado, detalhe com Ativar, tela atualizada, revisão privada, grupo) mostram uma linha por ferramenta sem o hash; regra de ferramenta única ou mista; quebra de linha antes de `Diretório`; Ativar omitido em lista longa, sem cortar — Verify: `go test ./internal/telegram -run 'ToolGrant|WholeServerCard|CwdLine|MixedGrant|ToolNamesAre|LongToolList|ConfirmCronCreationShows|GroupCardShows'`.

## 4. Decisões de Igor (tomadas em 2026-12-29)

- [x] 4.1 Pergunta 1 (só `mcp` para jobs com grant por ferramenta) — Verify: decisão escrita.
  - Evidência: decidido por Igor: só mcp (ver design, correções)
- [x] 4.2 Pergunta 2 (negar `connect`/`describe`/`search`/`instructions` em grant de servidor) — Verify: decisão escrita.
  - Evidência: decidido por Igor: negar connect/describe/search/instructions só para grant por ferramenta; grant de servidor inteiro não muda

## 5. Gate com servidor falso

- [x] 5.1 Uma entrada por servidor falso, cada uma com log próprio — Verify: arquivos de log separados.
  - Evidência: gate com servidor falso, um arquivo de log por entrada (fake/google, fake/vault)
- [x] 5.2 Escritas recusadas pelo bridge; nenhuma no log — Verify: log sem nomes de escrita.
  - Evidência: escritas bloqueadas antes do adaptador; nenhuma no log do google
- [x] 5.3 Leitura permitida aparece no log do servidor concedido — Verify: log.
  - Evidência: leituras concedidas chegam ao log (calendar_list_events, calendar_get_event, calendar_list_calendars)
- [x] 5.4 Nunca enviar nome de escrita a servidor real — Verify: registro.
  - Evidência: PARCIAL: na primeira tentativa de gate, uma chamada de leitura (controle, uma entrada real) alcançou a uma entrada real da configuração global; nenhuma escrita foi enviada. Gate refeito com HOME isolado.

## 6. Validação real (Rune e Telegram, v0.74.0)

- [x] 6.1 Grants ambíguos e mistos recusados no Telegram.
- [x] 6.2 Job com duas ferramentas concedidas executado duas vezes; leitura de calendário via MCP; uma terceira ferramenta não concedida recusada pela política nas duas execuções.
- [x] 6.3 Cartão de ativação lista cada ferramenta concedida.

## Seguimentos propostos (fora desta mudança, não marcados)

- [ ] S.1 Avisar o dono quando uma aprovação deixa de casar (mudança de config do servidor). Tratado na change `cron-approval-notice`.
- [ ] S.2 Jobs `once` presos em estado pendente.
- [ ] S.3 Data de término para jobs recorrentes (`/cron add` não tem).
