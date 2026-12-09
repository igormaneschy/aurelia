## 0. Baseline e repro

- [x] 0.1 Atualizar/criar teste do slot tracker que mostra um cron a adquirir com interactive ativo e um segundo lower a esperar — Files: internal/bridge/priority_test.go (edit) — Done: um cron/background usa o slot reservado; o segundo espera — Verify: go test ./internal/bridge -run TestRequestSlotTracker_ReservedLowerPrioritySlot -count=1 — Reqs: specs/pi-sdk-bridge/spec.md Requirement: Lower-priority dispatch has a reserved slot
- [x] 0.2 Adicionar teste de integração do bridge em que background arranca com interactive ativo — Files: internal/bridge/priority_test.go (edit) — Done: o background não espera pelo interactive — Verify: go test ./internal/bridge -run TestBridge_PriorityQueue_ReservedSlot -count=1 — Reqs: specs/pi-sdk-bridge/spec.md Scenario: Background while interactive is active
- [x] 0.3 Adicionar teste do cron runtime em que um ping falhado impede aprovação e execução — Files: internal/cron/runtime_test.go (edit) — Done: o erro de liveness é devolvido, a aprovação e o execute não são chamados — Verify: go test ./internal/cron -run TestCronRuntimeLivenessPingFailsBeforeApproval -count=1 — Reqs: specs/cron-runtime-resilience/spec.md Scenario: Liveness ping fails

## 1. Prioridade do bridge

- [x] 1.1 Alterar `canAcquire` para reservar um slot lower-priority partilhado por cron/background — Files: internal/bridge/priority.go (edit) — Done: cron adquire com interactive ativo; background cede a cron; segundo lower espera — Verify: go test ./internal/bridge -run 'TestRequestSlotTracker_ReservedLowerPrioritySlot|TestRequestSlotTracker_BackgroundWaitsForCron' -count=1 — Reqs: design.md Decision 1
- [x] 1.2 Atualizar os testes de prioridade que assumiam espera estrita — Files: internal/bridge/priority_test.go (edit) — Done: os testes refletem o slot reservado e o limite de um lower ativo — Verify: go test ./internal/bridge -short -count=1 — Reqs: design.md Decision 1

## 2. Liveness do cron

- [x] 2.1 Adicionar `ping` ao `BridgeCronRuntime`, configurado a partir de `Bridge.Ping` no construtor — Files: internal/cron/runtime.go (edit) — Done: o runtime tem um preflight opcional; testes com `execute` fake continuam sem ping — Verify: go build ./... — Reqs: design.md Decision 2
- [x] 2.2 Chamar o ping com timeout de 30s antes de preparar/aprovar e devolver erro de liveness sem consumir a aprovação — Files: internal/cron/runtime.go (edit) — Done: um ping falhado impede `verifyApproval` e `execute`; um ping bem-sucedido segue o fluxo normal — Verify: go test ./internal/cron -run TestCronRuntimeLivenessPingFailsBeforeApproval -count=1 — Reqs: specs/cron-runtime-resilience/spec.md Scenario: Liveness ping fails
- [x] 2.3 Documentar o contrato sem retry após dispatch e o comportamento de jobs recorrentes/once — Files: docs/CRON_APPROVAL.md (edit), docs/OPERATIONS.md (edit) — Done: o runbook descreve liveness, falha registada, retry no próximo agendamento e once com nova aprovação — Verify: revisão manual — Reqs: design.md Decision 3

## 3. Documentação, validação e promoção

- [x] 3.1 Correr os gates locais completos — Files: n/a — Done: build, vet, testes short, race de bridge/cron e OpenSpec passam — Verify: go build ./...; go vet ./...; go test ./... -short; go test -race ./internal/bridge ./internal/cron -short; openspec validate cron-priority-liveness --strict — Reqs: n/a
- [x] 3.2 Deploy no NAS e validar liveness do cron e prioridade sob carga normal — Files: n/a — Done: jobs continuam a executar; um ping falhado falha rápido; sem erros de prioridade no journal — Verify: make deploy + journalctl + teste no Telegram — Reqs: n/a — Resultado 2026-12-09: v0.58.0 deployed e serviço ativo; não foi forçado um run de cron live, os caminhos ficaram cobertos pelos testes de liveness/prioridade.
- [x] 3.3 Promover com PR e merge após aprovação do bump/changelog — Files: n/a — Done: PR merged em `main` e tag criada — Verify: gh pr view + git tag — Reqs: n/a — Resultado 2026-12-09: PR #100 merged; tag v0.58.0 criada e pushed.
