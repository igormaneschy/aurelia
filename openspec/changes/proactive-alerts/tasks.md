# Tasks — proactive-alerts

Estado: change planejada. Nenhuma entrada de MCP, job de cron ou código foi criado.

## 0. Piloto (Fase 0)

- [x] 0.1 Leitura somente-leitura do NAS: nomes de servidores, nomes de chaves das entradas, nomes de ferramentas do cache e versão instalada do adapter (7.0.1). Feita pelo agente em 29/12/2026, sem valores nem chamadas — Verify: registro em `design.md`.
- [ ] 0.2 Igor faz backup de `mcp.json` e adiciona a entrada filtrada, com o mesmo comando, argumentos e diretório da entrada normal e `includeTools` da decisão 1 — Done: listagem mostra só essas ferramentas; a entrada normal segue completa — Verify: listagem pelo gateway de MCP (leitura). Reversível: restaurar o backup.
- [ ] 0.3 Gate G2 (teste de recusa): pela entrada filtrada, chamar uma ferramenta de criação de evento com argumentos vazios — Done: recusa ou erro de validação, nenhum evento criado — Verify: resposta registrada e agenda conferida sem evento novo.
- [ ] 0.4 Gate G4 (login): consulta de calendário pela entrada filtrada responde sem novo login — Done: resposta de leitura — Verify: chamada de leitura registrada.
- [ ] 0.5 Igor cria o job de cron com grant só da entrada filtrada, sem cwd e sem ferramentas nativas (decisão 5), com o prompt de `design.md`, e aprova — Done: aprovação registrada — Verify: listagem de cron mostra o grant. Reversível: pausar ou apagar o job.
- [ ] 0.6 Teste de silêncio: execução sem eventos termina `ignored`, sem mensagem — Verify: status da execução.
- [ ] 0.7 Piloto de 14 dias com três execuções por dia: Igor marca útil ou não útil e anota repetições; custo por execução registrado — Done: contagens e custo — Verify: registro das execuções.
- [ ] 0.8 Decisão de sair do piloto pelo critério da Fase 2 (`design.md`) — Done: decisão escrita de Igor.

## 1. Gates do caminho determinístico (Fase 1)

- [ ] 1.1 Ler a lista completa de exports de `index.ts` do pi-mcp-adapter instalado e registrar se há chamada de ferramenta fora de sessão de agente — Done: nota com arquivo e linha; o que não for confirmado fica não verificado — Verify: leitura do código instalado.
- [ ] 1.2 Decidir entre a API do adapter e dependência de cliente MCP no bridge. Dependência exige aprovação — Done: decisão registrada.

## 2. Fase 1 (só após 0.8 e 1.1)

- [ ] 2.1 Criar `bridge/alerts_source.ts` (create): chamada de leitura de allowlist fixa, sem modelo — Done: ferramenta fora da allowlist é recusada — Verify: teste do bridge (script existente) ou `go test ./internal/bridge -run TestAlertsSourceAllowlist -count=1`.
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

- [ ] 3.1 `go test ./... -short`, `go vet ./...`, `openspec validate proactive-alerts --strict` e self-review — Done: resultados reais anexados.
- [ ] 3.2 Validação live no NAS após aprovação — Done: Igor confirma.

## 4. Fases 2 a 4 (esboço, sem tarefas detalhadas)

- Fase 2: e-mail por remetente ou etiqueta. Entra só com o critério de `design.md` atendido e aprovação de Igor.
- Fase 3: resumo por LLM sem ferramentas. Aprovação própria e escolha de provedor.
- Fase 4: push em vez de polling. Aprovação própria e escolha do mecanismo.

## Decisões em aberto

Só as cinco decisões antes do piloto, em `proposal.md`. As decisões das fases seguintes estão em `design.md`.