# Tasks — proactive-alerts

Todas as tarefas estão abertas: change apenas planejada. Nenhuma implementação, job de cron ou configuração foi criada.

## 0. Piloto sem código (Fase 0)

- [ ] 0.1 Igor verifica no NAS, em leitura, os nomes dos servidores MCP configurados e os nomes das ferramentas de leitura e de escrita — Done: lista de nomes registrada, sem valores — Verify: decisão escrita de Igor.
- [ ] 0.2 Gate de negação: confirmar se o perfil do cron consegue negar as ferramentas listadas em `design.md` — Done: resultado registrado; se não houver negação, o piloto não começa — Verify: teste com job de teste aprovado por Igor.
- [ ] 0.3 Igor cria e aprova um job de cron de teste e confirma que uma execução sem aviso termina como `ignored` (`internal/cron/runtime.go:240-241`) — Done: status observado — Verify: `aurelia cron list` e registro da execução.
- [ ] 0.4 Rodar o piloto pelo período decidido, registrando útil ou não útil por aviso e o custo por execução — Done: planilha ou nota com contagens — Verify: campos `CostUSD`/tokens da execução.

## 1. Gate do caminho determinístico (Fase 1)

- [ ] 1.1 Ler a lista completa de exports de `index.ts` do pi-mcp-adapter e registrar se há chamada de ferramenta fora de sessão — Done: nota com referência de arquivo e linha; o que não for confirmado fica como não verificado — Verify: leitura do código instalado.
- [ ] 1.2 Decidir entre a API do adaptador e uma dependência de cliente MCP no bridge; dependência exige aprovação — Done: decisão registrada — Verify: aprovação escrita de Igor quando houver dependência.

## 2. Fase 1 (detalhada, só após gates 0.2 e 1.1)

- [ ] 2.1 Criar `bridge/alerts_source.ts` (create): chamada de leitura de allowlist fixa, sem modelo — Done: ferramenta fora da allowlist é recusada — Verify: `cd bridge && npm test -- alerts_source` (se o script existir) ou teste Go equivalente em `internal/bridge`.
- [ ] 2.2 Criar `internal/alerts/outbox_store.go` (create): SQLite com chave estável única e estados `pending`, `sent`, `discarded` — Done: chave repetida não gera segunda linha — Verify: `go test ./internal/alerts -run TestOutboxStableKeyNoDuplicate -count=1`.
- [ ] 2.3 Criar `internal/alerts/baseline.go` (create): primeira sincronização sem aviso — Verify: `go test ./internal/alerts -run TestFirstSyncNoAlerts -count=1`.
- [ ] 2.4 Criar `internal/alerts/reconcile.go` (create): evento movido e cancelado — Verify: `go test ./internal/alerts -run TestReconcileMovedCancelled -count=1`.
- [ ] 2.5 Criar `internal/alerts/rules.go` (create): janela, horário silencioso, teto, pausa e expiração, rechecados no envio — Verify: `go test ./internal/alerts -run TestRulesRecheckedAtSend -count=1`.
- [ ] 2.6 Criar `internal/alerts/service.go` (create): tick e recuperação no início — Verify: `go test ./internal/alerts -run TestRestartRecovery -count=1`.
- [ ] 2.7 Criar `internal/telegram/alerts_sender.go` (create): adaptador fino com destinatário fixo — Verify: `go test ./internal/telegram -run TestAlertSenderFixedRecipient -count=1`.
- [ ] 2.8 Credencial revogada pausa e avisa uma vez — Verify: `go test ./internal/alerts -run TestRevokedSourcePausesAndNotifiesOnce -count=1`.
- [ ] 2.9 Texto de evento é dado — Verify: `go test ./internal/alerts -run TestEventTextIsData -count=1`.
- [ ] 2.10 `internal/config` (edit): seção `alerts`, desligada por padrão — Verify: `go test ./internal/config -run TestAlertsConfigDefaults -count=1`.
- [ ] 2.11 `cmd/aurelia/app.go` (edit): wiring — Verify: `go build ./...`.

## 3. Validação

- [ ] 3.1 `go test ./... -short`, `go vet ./...`, `openspec validate proactive-alerts --strict` e self-review — Done: resultados reais anexados.
- [ ] 3.2 Validação live no NAS após aprovação — Done: Igor confirma.

## 4. Fases 2 a 4 (esboço, sem tarefas detalhadas)

- Fase 2: e-mail por remetente ou etiqueta. Entra só com o critério determinístico de `design.md` atendido e aprovação de Igor.
- Fase 3: resumo por LLM sem ferramentas. Exige aprovação própria e escolha de provedor.
- Fase 4: push em vez de polling. Exige aprovação própria e decisão do mecanismo.

## Decisões em aberto

Ver a seção "Decisões em aberto" de `proposal.md`. Nenhuma decisão aqui está aprovada.