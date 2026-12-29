# Tasks — proactive-alerts

Estado: planejamento. Igor aprovou a entrada filtrada no NAS, com backup. Ela foi restaurada depois de um gate que não concluiu, e nenhum job, agente ou reinício foi criado.

## 0R. Piloto revisado (Fase 0; prevalece sobre a seção 0)

- [ ] 0R.1 Implementar `cron-mcp-tool-grants` (tarefas 1–3) e concluir o gate 5.1–5.4 com servidor falso — Verify: registro do gate.
- [ ] 0R.2 v0.73.5 em produção — Verify: versão e mudança de comportamento verificadas.
- [ ] 0R.3 Igor decide as perguntas 1 e 2 de `cron-mcp-tool-grants/design.md` — Verify: decisão escrita.
- [ ] 0R.4 Igor cria o job com o comando de `design.md` (seção Piloto revisado) e aprova a revisão — Verify: cartão com três linhas de ferramenta.
- [ ] 0R.5 Piloto de 7 dias; cancelar o job no sétimo dia — Verify: registro de avisos úteis e não úteis.

## 0. Piloto (Fase 0; seções antigas, ver 0R)

- [x] 0.1 Leitura somente-leitura do NAS: nomes de servidores, chaves de entradas, nomes de ferramentas do cache e versão do adapter (7.0.1), sem valores — 29/12/2026 — Verify: registro em `design.md`.
- [x] 0.2a Backup de `mcp.json` criado e verificado por SHA-256 — 29/12/2026 — Verify: `sha256sum` igual ao original.
- [x] 0.2b (substituído pelo grant por ferramenta) Entrada `agenda-leitura` adicionada, com verificação estrutural — 29/12/2026 — Verify: entradas antigas iguais ao backup; uma chave a mais.
- [ ] 0.2c Entrada `agenda-leitura` **revertida**: o gate não concluiu, e a regra de rollback foi aplicada. Repetir 0.2b só depois de corrigido o harness — Verify: SHA-256 igual ao backup.
- [ ] 0.3 Gate G1: **FALHOU** em 29/12/2026 (servidor falso: `leitura` listou 18 ferramentas) — Verify: saída em `design.md`, itens 1 e 9.
- [ ] 0.4 Gate G2: **FALHOU** em 29/12/2026 (chamadas de escrita pela entrada `leitura` foram aceitas pelo servidor falso) — Verify: log por entrada ainda não existe.
- [ ] 0.5 Gate G3: **PARCIAL** em 29/12/2026 (entrada normal listou 18; chamada de leitura apareceu no log, o que prova que o log detecta vazamento) — Verify: saída registrada.
- [ ] 0.3a Investigar por que `includeTools` não filtrou e repetir G1–G2 com log por entrada, sem chamada de escrita a servidor real — Verify: novo registro de saída.
- [ ] 0.6 Gate G4: **NÃO EXECUTADO** (servidor real não usado nesta fase) — Verify: registro de leitura única com contagem.
- [x] 0.7a Lista final verificada por teste temporário, não commitado: opção (ii) dá `[mcp]`; opção (i) dá web e memória (ver `design.md`) — 29/12/2026 — Verify: saída registrada em `design.md`.
- [ ] 0.7 Agente de piloto (opção ii, sem `capability_profile` nem `allowed_tools`, negação completa) criado pelo Igor, com reinício aprovado — Verify: gate G5 no NAS: lista final exatamente `[mcp]`, antes de aprovar o job.
- [ ] 0.8 Teste de silêncio: execução sem eventos termina `ignored`, sem mensagem — Verify: status da execução.
- [ ] 0.9 Piloto de 7 dias, uma execução por dia às 07:00: Igor marca útil ou não útil e anota repetições; custo registrado — Verify: registro.
- [ ] 0.10 Decisão de sair do piloto pelo critério da Fase 2 — Verify: decisão escrita de Igor.

## 1. Gates do caminho determinístico (Fase 1)

- [ ] 1.1 Ler a lista completa de exports de `index.ts` do pi-mcp-adapter instalado e registrar se há chamada de ferramenta fora de sessão de agente — Verify: nota com arquivo e linha.
- [ ] 1.2 Decidir entre a API do adapter e dependência de cliente MCP no bridge. Dependência exige aprovação.

## 2. Fase 1 (só após 0.10 e 1.1)

- [ ] 2.1 Criar `bridge/alerts_source.ts` (create): chamada de leitura de allowlist fixa, sem modelo — Verify: teste do bridge.
- [ ] 2.2 Criar `internal/alerts/outbox_store.go` (create): SQLite com chave estável única e estados `pending`, `sent`, `discarded` — Verify: `go test ./internal/alerts -run TestOutboxStableKeyNoDuplicate -count=1`.
- [ ] 2.3 Criar `internal/alerts/baseline.go` (create): primeira sincronização sem aviso — Verify: `go test ./internal/alerts -run TestFirstSyncNoAlerts -count=1`.
- [ ] 2.4 Criar `internal/alerts/reconcile.go` (create): evento movido e cancelado — Verify: `go test ./internal/alerts -run TestReconcileMovedCancelled -count=1`.
- [ ] 2.5 Criar `internal/alerts/rules.go` (create): janela, horário silencioso, teto, pausa e expiração, rechecados no envio — Verify: `go test ./internal/alerts -run TestRulesRecheckedAtSend -count=1`.
- [ ] 2.6 Criar `internal/alerts/service.go` (create): tick e recuperação no início — Verify: `go test ./internal/alerts -run TestRestartRecovery -count=1`.
- [ ] 2.7 Criar `internal/telegram/alerts_sender.go` (create): adaptador fino com destinatário fixo — Verify: `go test ./internal/telegram -run TestAlertSenderFixedRecipient -count=1`.
- [ ] 2.8 Credencial revogada pausa a fonte e avisa uma vez — Verify: `go test ./internal/alerts -run TestRevokedSourcePausesAndNotifiesOnce -count=1`.
- [ ] 2.9 Texto de evento é dado — Verify: `go test ./internal/alerts -run TestEventTextIsData -count=1`.
- [ ] 2.10 `internal/config` (edit): seção `alerts`, desligada por padrão — Verify: `go test ./internal/config -run TestAlertsConfigDefaults -count=1`.
- [ ] 2.11 `cmd/aurelia/app.go` (edit): wiring — Verify: `go build ./...`.

## 3. Validação

- [ ] 3.1 `go test ./... -short`, `go vet ./...`, `openspec validate proactive-alerts --strict` e self-review.
- [ ] 3.2 Validação live no NAS após aprovação.

## 4. Fases 2 a 4 (esboço)

- Fase 2: e-mail por remetente ou etiqueta. Só com o critério de `design.md` e aprovação de Igor.
- Fase 3: resumo por LLM sem ferramentas. Aprovação própria e escolha de provedor.
- Fase 4: push em vez de polling. Aprovação própria e mecanismo escolhido.

## Decisões

As cinco decisões do piloto estão em `proposal.md`. As decisões das fases seguintes estão em `design.md`.