## 0. Repro

- [x] 0.1 Teste de muitas sessões sem `Reset` que verifica o limite do mapa e a preservação da sessão mais recente — Files: internal/session/token_guard_test.go (edit) — Done: o teste falha com o mapa ilimitado e passa com o despejo LRU — Verify: go test ./internal/session -run TestTokenGuard_EntriesStayBoundedWithoutReset -count=1 — Reqs: specs/long-session-ux/spec.md Scenario: Many sessions without reset stay bounded
- [x] 0.2 Teste que prova que a policy altera o limiar de compactação e que zero usa o default — Files: internal/session/token_guard_test.go (edit) — Done: limiares 2, 5 e 0 produzem as contagens de escalada esperadas — Verify: go test ./internal/session -run TestTokenGuard_PolicyControlsStallThreshold -count=1 — Reqs: specs/long-session-ux/spec.md Scenario: Policy controls the compact threshold

## 1. Implementação

- [x] 1.1 Limitar `TokenGuard.entries` com `maxTokenGuardEntries` e despejo LRU por `useSeq` — Files: internal/session/token_guard.go (edit) — Done: o mapa nunca excede o limite e a sessão usada mais recentemente mantém o estado — Verify: go test ./internal/session -count=1
- [x] 1.2 Adicionar `LifecyclePolicy.LargeTurnsBeforeCompact` e usá-lo em `largeTurnsBeforeCompact` com fallback ao default — Files: internal/session/lifecycle.go, internal/session/token_guard.go (edit) — Done: a policy controla o limiar; zero usa `DefaultLargeTurnsBeforeCompact` — Verify: go test ./internal/session -run TestTokenGuard_PolicyControlsStallThreshold -count=1
- [x] 1.3 Expor `session_lifecycle.large_turns_before_compact` com default, normalização, validação e mapeamento para a policy — Files: internal/config/config.go (edit) — Done: Load preenche o default e Validate rejeita <= 0 — Verify: go test ./internal/config -run TestSessionLifecycleConfig -count=1

## 2. Validação e promoção

- [x] 2.1 Correr os gates locais completos — Files: n/a — Done: build, vet, testes short, race do session e OpenSpec passam — Verify: go build ./...; go vet ./...; go test ./... -short; go test -race ./internal/session -short; openspec validate token-guard-bounded-state --strict — Reqs: n/a
- [x] 2.2 Deploy no NAS e confirmar o daemon activo com o default aplicado — Files: n/a — Done: `make deploy` concluído, `aurelia.service` activo e sem erros de arranque no journal; a config existente omite a chave e o runtime usa o default 3 — Verify: make deploy + systemctl --user is-active + journalctl sem erros + testes de config — Reqs: n/a — Resultado 2026-12-09: v0.59.1 binary deployed; serviço active; `large_turns_before_compact` ausente na config ⇒ default 3 em memória.
- [x] 2.3 Promover com PR e merge após aprovação do bump/changelog — Files: n/a — Done: PR aberto e merged em `main`; tag da versão criada e pushed — Verify: gh pr view + git tag — Reqs: n/a — Resultado 2026-12-09: PR #103 merged; tag v0.59.1 criada e pushed.