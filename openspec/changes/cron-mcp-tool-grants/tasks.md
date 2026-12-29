# Tasks — cron-mcp-tool-grants

Estado: proposta. Nenhum código de produção ainda; outro executor altera os mesmos arquivos de cron para v0.73.5.

## 1. Política e grant (depois de v0.73.5)

- [ ] 1.1 Criar `bridge/cron-mcp-policy.ts` com `evaluateCronMCPCall` e tabela de testes (D3, D4, desvios) — Verify: `npx tsx --test bridge/cron-mcp-policy.test.ts`.
- [ ] 1.2 Trocar o bloco de `evaluateCronMCPPolicy` (`bridge/index.ts:2165-2220`) pela chamada nova — Verify: testes existentes de política continuam verdes.
- [ ] 1.3 Campo `allowed_mcp_tools` no contexto de segurança (Go e bridge), omitido quando vazio — Verify: `go test ./internal/cron -run Fingerprint`.

## 2. Parse, validação e fingerprint

- [ ] 2.1 Parse `servidor/ferramenta` e conflitos de D5 em `internal/cron/mcp_servers.go` — Verify: teste de tabela com cada linha de D5.
- [ ] 2.2 Regressão: hash da definição de grant só de servidor igual ao gravado antes da mudança — Verify: `go test ./internal/cron -run TestApprovalFingerprintPlainGrantStable`.
- [ ] 2.3 Flags `--mcp-server servidor/ferramenta` em `internal/telegram/cron_handlers.go` e uso em `cronUsage` — Verify: teste do parser de flags.

## 3. Cartão e prompt

- [ ] 3.1 Uma linha por ferramenta no cartão (`cron_approval.go:42-44`); texto fixo de `:50` atualizado — Verify: teste do texto do cartão.
- [ ] 3.2 Prompt lista ferramentas permitidas (`runtime.go:538-548`) — Verify: teste de `buildMCPInstructions`.

## 4. Decisões de Igor

- [ ] 4.1 Pergunta 1 (só `mcp` para jobs com grant por ferramenta) — Verify: decisão escrita.
- [ ] 4.2 Pergunta 2 (negar `connect`/`describe`/`search`/`instructions` em grant de servidor) — Verify: decisão escrita.

## 5. Gate com servidor falso

- [ ] 5.1 Uma entrada por servidor falso, cada uma com log próprio — Verify: arquivos de log separados.
- [ ] 5.2 Escritas recusadas pelo bridge; nenhuma no log — Verify: log sem nomes de escrita.
- [ ] 5.3 Leitura permitida aparece no log do servidor concedido — Verify: log.
- [ ] 5.4 Nunca enviar nome de escrita a servidor real — Verify: registro.

## Seguimentos propostos (fora desta mudança, não marcados)

- [ ] S.1 Avisar o dono quando uma aprovação deixa de casar (mudança de config do servidor).
- [ ] S.2 Jobs `once` presos em estado pendente.
- [ ] S.3 Data de término para jobs recorrentes (`/cron add` não tem).
