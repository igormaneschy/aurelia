## 0. Repro

- [x] 0.1 Criar teste que abre 32 streams normais e exige que `Ping` responda — Files: internal/bridge/bridge_test.go (edit) — Done: o teste falha no código atual com "too many active request streams" e passa com o slot de probe — Verify: go test ./internal/bridge -run TestBridge_PingAllowedAtOrdinaryStreamCap -count=1 — Reqs: specs/pi-sdk-bridge/spec.md Scenario: Ping at the ordinary stream cap

## 1. Implementação

- [x] 1.1 Adicionar o slot de probe ao `aggregateStreamBudget` com acquire/release próprios — Files: internal/bridge/event_buffer.go (edit) — Done: o probe não incrementa o contador normal nem o de controlo e é libertado no close — Verify: go test ./internal/bridge -run TestBridge_PingAllowedAtOrdinaryStreamCap -count=1 — Reqs: design.md Decision 1
- [x] 1.2 Adicionar o kind de stream probe e escolhê-lo para `req.Command == "ping"` em `Execute` — Files: internal/bridge/bridge.go (edit), internal/bridge/event_buffer.go (edit) — Done: `Ping` adquire o slot de probe; pedidos normais continuam rejeitados no cap — Verify: go test ./internal/bridge -run 'TestBridge_PingAllowedAtOrdinaryStreamCap|TestBridge_CancelRequest_AllowedAtOrdinaryStreamCap' -count=1 — Reqs: design.md Decision 2
- [x] 1.3 Garantir que um pedido normal no cap continua a falhar e que o cancelamento continua disponível — Files: internal/bridge/bridge_test.go (edit) — Done: os testes de cap normal e de cancelamento passam com o probe slot ativo — Verify: go test ./internal/bridge -run 'TestBridge_.*OrdinaryStreamCap' -count=1 — Reqs: specs/pi-sdk-bridge/spec.md Scenario: Ordinary request at the cap

## 2. Validação e promoção

- [x] 2.1 Correr os gates locais completos — Files: n/a — Done: build, vet, testes short, race do bridge e OpenSpec passam — Verify: go build ./...; go vet ./...; go test ./... -short; go test -race ./internal/bridge -short; openspec validate bridge-probe-resilience --strict — Reqs: n/a
- [x] 2.2 Deploy no NAS e verificar liveness sob carga normal — Files: n/a — Done: o daemon responde a `/status` e o journal não mostra falhas de ping — Verify: make deploy + journalctl + teste no Telegram — Reqs: n/a — Resultado 2026-12-08: v0.57.4 deployed e serviço ativo; a saturação de 32 streams não foi forçada em produção, ficou coberta por `TestBridge_PingAllowedAtOrdinaryStreamCap`.
- [x] 2.3 Promover com PR e merge após aprovação do bump/changelog — Files: n/a — Done: PR merged em `main` e tag criada — Verify: gh pr view + git tag — Reqs: n/a — Resultado 2026-12-08: PR #96 merged; tag v0.57.4 criada e pushed.
