## 1. Bump e validação do SDK

- [ ] 1.1 Correr `scripts/sync-pi-sdk.sh --version 1.8.0` e confirmar que os dois pins e o lockfile ficam em 1.8.0 — Files: bridge/package.json, bridge/package-lock.json, internal/bridge/pi_sdk.go (edit) — Done: `piSDKVersion` e o manifest dizem 1.8.0 — Verify: grep -n 'piSDKVersion = "1.8.0"' internal/bridge/pi_sdk.go && npm view @earendil-works/pi-coding-agent version — Reqs: design.md Decision 1
- [ ] 1.2 Resolver qualquer quebra de API do SDK 1.8.0 no bridge e manter typecheck/testes verdes — Files: bridge/*.ts (edit se necessário) — Done: `npx tsc --noEmit`, `npm test` e `go test ./internal/bridge/... -short` passam — Verify: cd bridge && npx tsc --noEmit && npm test; cd .. && go test ./internal/bridge/... -short — Reqs: design.md Decision 2
- [ ] 1.3 Atualizar `docs/pi-sdk-api-validation.md` para 1.8.0 com a evidência dos testes — Files: docs/pi-sdk-api-validation.md (edit) — Done: o documento diz 1.8.0 e regista os testes executados — Verify: revisão manual — Reqs: n/a

## 2. Gates e deploy

- [ ] 2.1 Correr os gates locais completos — Files: n/a — Done: build, vet, testes short, race do bridge e OpenSpec passam — Verify: go build ./...; go vet ./...; go test ./... -short; go test -race ./internal/bridge -short; openspec validate pi-sdk-1-8-0 --strict — Reqs: n/a
- [ ] 2.2 Deploy no NAS e validar o catálogo `/model` e uma query real — Files: n/a — Done: o daemon reinstala o SDK 1.8.0, `/model` mostra o catálogo novo e uma query responde — Verify: make deploy + journalctl + teste no Telegram — Reqs: n/a
- [ ] 2.3 Promover com PR e merge após aprovação do bump/changelog — Files: n/a — Done: PR merged em `main` e tag criada — Verify: gh pr view + git tag — Reqs: n/a