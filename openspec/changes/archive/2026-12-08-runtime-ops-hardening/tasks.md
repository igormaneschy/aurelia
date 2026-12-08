## 0. Baseline e repro

- [x] 0.1 Criar teste que cancela o contexto com o canal de origem aberto e exige que `proxyChannel` feche a saída — Files: internal/pipeline/query_execute_test.go (create) — Done: o teste falha/bloqueia sem o ctx e passa a fechar a saída após o cancelamento — Verify: go test ./internal/pipeline -run TestProxyChannelStopsOnContextCancel -count=1 — Reqs: specs/runtime-operations/spec.md Requirement: Bridge event proxies stop on cancellation
- [x] 0.2 Criar teste para o drain de erro terminar no cancelamento do contexto — Files: internal/pipeline/query_execute_test.go (edit) — Done: `drainChannel` retorna quando o ctx é cancelado e não bloqueia com a origem aberta — Verify: go test ./internal/pipeline -run TestDrainChannelStopsOnContextCancel -count=1 — Reqs: specs/runtime-operations/spec.md Scenario: Error drain stops on cancellation
- [x] 0.3 Criar teste de `Load` que não regrava um ficheiro normalizado — Files: internal/config/config_test.go (edit) — Done: o `mtime` permanece igual após `Load` sobre um ficheiro já normalizado — Verify: go test ./internal/config -run TestLoadDoesNotRewriteNormalizedConfig -count=1 — Reqs: specs/runtime-operations/spec.md Scenario: Normalized file is not rewritten
- [x] 0.4 Criar teste de falha do rename que não deixa ficheiro temporário nem corrompe o destino — Files: internal/config/config_test.go (edit) — Done: o erro é devolvido, o ficheiro antigo permanece e não ficam temporários na pasta — Verify: go test ./internal/config -run TestWriteConfigFileCleansTempOnRenameFailure -count=1 — Reqs: specs/runtime-operations/spec.md Requirement: Config writes are atomic
- [x] 0.5 Criar teste que verifica linhas legacy de `log` no handler JSON com `component=legacy_log` — Files: internal/observability/logger_test.go (edit) — Done: a linha legacy é JSON válido após `InitLogger` com formato json — Verify: go test ./internal/observability -run TestInitLoggerRoutesLegacyLog -count=1 — Reqs: specs/runtime-operations/spec.md Requirement: Logging uses the configured format from bootstrap

## 1. Proxy do pipeline

- [x] 1.1 Passar o contexto a `proxyChannel` e ao drain de erro e fechar a saída quando o ctx terminar — Files: internal/pipeline/query_execute.go (edit) — Done: o proxy e o drain terminam com a origem aberta e não deixam goroutines bloqueadas — Verify: go test ./internal/pipeline -run 'TestProxyChannelStopsOnContextCancel|TestDrainChannelStopsOnContextCancel' -count=1 — Reqs: design.md Decision 1
- [x] 1.2 Atualizar o caller em `validateChannel` para usar o proxy ctx-aware — Files: internal/pipeline/query_execute.go (edit) — Done: o caminho de erro e o caminho normal compilam e os testes de cancelamento passam — Verify: go test ./internal/pipeline -short -count=1 — Reqs: design.md Decision 1

## 2. Config atómica

- [x] 2.1 Implementar `writeConfigFile` com `os.CreateTemp` no mesmo diretório, 0600, write+sync+close+rename e limpeza do temporário — Files: internal/config/config.go (edit) — Done: o ficheiro final é substituído atomicamente e o temporário não fica em caso de erro — Verify: go test ./internal/config -run 'TestWriteConfigFileCleansTempOnRenameFailure|TestLoad_CreatesDefaultAppConfigWhenMissing' -count=1 — Reqs: design.md Decision 2
- [x] 2.2 Confirmar que `Load` não reescreve um ficheiro já normalizado e manter o rewrite apenas quando `sameFileConfig` difere — Files: internal/config/config.go (edit) — Done: o teste de mtime passa sem alterar o comportamento de migração — Verify: go test ./internal/config -run TestLoadDoesNotRewriteNormalizedConfig -count=1 — Reqs: specs/runtime-operations/spec.md Scenario: Normalized file is not rewritten

## 3. Logger

- [x] 3.1 Mover `InitLogger` para `bootstrapApp` imediatamente após `config.Load` e remover a chamada duplicada de `main` — Files: cmd/aurelia/app.go (edit), cmd/aurelia/main.go (edit) — Done: os logs de memória/deps/bridge após o config load usam o formato configurado — Verify: go build ./... — Reqs: design.md Decision 3
- [x] 3.2 Substituir `dedupWriter` por um writer que encaminha `log` para slog com `component=legacy_log` e flags limpos — Files: internal/observability/logger.go (edit) — Done: linhas de `log.Printf` aparecem no handler configurado, sem prefixo de timestamp duplicado — Verify: go test ./internal/observability -run TestInitLoggerRoutesLegacyLog -count=1 — Reqs: design.md Decision 3

## 4. Documentação, validação e promoção

- [x] 4.1 Documentar o comportamento de cancelamento do proxy, escrita atómica e logging em `docs/OPERATIONS.md` — Files: docs/OPERATIONS.md (edit) — Done: o runbook descreve a garantia e a fronteira dos logs pré-config — Verify: revisão manual — Reqs: n/a
- [x] 4.2 Correr os gates locais completos — Files: n/a — Done: build, vet, testes short, race e OpenSpec passam — Verify: go build ./...; go vet ./...; go test ./... -short; go test -race ./internal/pipeline ./internal/config ./internal/observability -short; openspec validate runtime-ops-hardening --strict — Reqs: n/a — Resultado 2026-12-08: todos passaram.
- [x] 4.3 Deploy no NAS e verificar logs JSON/de arranque e uma query real — Files: n/a — Done: o daemon arranca com o formato configurado e responde no Telegram — Verify: make deploy + journalctl + teste no Telegram — Reqs: n/a — Resultado 2026-12-08: startup mostra `logger initialized` e linhas legacy com `component=legacy_log`; query real `run-1796766788395554825` completou com `session usage`; serviço ativo.
- [x] 4.4 Promover com PR e merge após aprovação do bump/changelog — Files: n/a — Done: PR merged em `main` e tag criada — Verify: gh pr view + git tag — Reqs: n/a — Resultado 2026-12-08: PR #94 merged em `main`; tag v0.57.2 criada e pushed.
