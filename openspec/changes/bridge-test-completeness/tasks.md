# Tasks

## 1. Investigação (sem alterar contagem nem lista)

- [ ] 1.1 Comparar as duas últimas entradas marcadas HARD da saída do CI #140 (874/108) e da execução local (876/109) — Files: nenhum (somente leitura de log) — Done: tabela com nome e status de cada entrada, registrada em `design.md` — Verify: `cd bridge && npm test 2>&1 | tail -n 60` e o log do CI #140 — Reqs: Decisions 1
- [ ] 1.2 Verificar se o `*.test.ts` de `bridge/node_modules/` entra em alguma descoberta por glob e se o runner de CI o executaria — Files: nenhum — Done: resultado registrado como comprovado ou como hipótese em `design.md` — Verify: `find bridge -name '*.test.ts' -not -path '*/node_modules/*' | wc -l` e `find bridge -name '*.test.ts' | wc -l` — Reqs: Decisions 1
- [ ] 1.3 Registrar em `design.md` a causa comprovada, ou o que foi descartado e o que falta para comprovar — Files: `openspec/changes/bridge-test-completeness/design.md` (edit) — Done: nenhuma afirmação de causa sem evidência de comando — Verify: leitura do arquivo — Reqs: Requirement "Registered test files MUST match discovered test files"

## 2. Teste negativo primeiro

- [ ] 2.1 Criar `bridge/test-discovery.test.ts` com a função pura de comparação e um teste que usa fixture sintética em diretório temporário com um `*.test.ts` omitido — Files: `bridge/test-discovery.test.ts` (create) — Done: o teste afirma que a comparação reporta exatamente o arquivo omitido — Verify: `cd bridge && npx tsx --test test-discovery.test.ts` falha antes da implementação e passa depois — Reqs: Requirement "The guard MUST be proven by a negative test"
- [ ] 2.2 Adicionar teste de que um `*.test.ts` dentro de `node_modules` é ignorado — Files: `bridge/test-discovery.test.ts` (edit) — Done: fixture com `node_modules/x.test.ts` não gera falha — Verify: `cd bridge && npx tsx --test test-discovery.test.ts` — Reqs: Requirement "Dependency directories MUST be excluded from discovery"
- [ ] 2.3 Adicionar teste de que `audit-summary-contract.test.ts` não registrado faz a guarda falhar com esse nome — Files: `bridge/test-discovery.test.ts` (edit) — Done: mensagem contém o nome do arquivo — Verify: `cd bridge && npx tsx --test test-discovery.test.ts` — Reqs: Requirement "Writer test of A3 is covered"

## 3. Guarda sobre o diretório real

- [ ] 3.1 Implementar a descoberta de primeiro nível (`readdir` com `withFileTypes`) e o teste sobre `bridge/` real, comparando com a lista do script `test` sem constante numérica — Files: `bridge/test-discovery.test.ts` (edit) — Done: nenhum número de teste ou de arquivo no código da guarda — Verify: `grep -nE '[0-9]{2,}' bridge/test-discovery.test.ts` sem literal de contagem — Reqs: Requirement "Registered test files MUST match discovered test files"
- [ ] 3.2 Registrar `test-discovery.test.ts` no script `test` de `bridge/package.json`, mantendo `tsx --test --test-force-exit` e os demais arquivos — Files: `bridge/package.json` (edit) — Done: o script contém o novo arquivo e nenhum outro foi removido — Verify: `node -p "require('./bridge/package.json').scripts.test.includes('test-discovery.test.ts')"` retorna `true` — Reqs: Requirement "The change MUST keep the runner and CI unchanged"

## 4. Validação

- [ ] 4.1 Confirmar que o conjunto descoberto é igual ao listado no script `test` — Files: nenhum — Done: diferença vazia — Verify: comando de comparação de conjuntos executado em `bridge/` com saída vazia — Reqs: Requirement "Registered test files MUST match discovered test files"
- [ ] 4.2 Rodar typecheck e suíte do bridge — Files: nenhum — Done: ambos verdes — Verify: `cd bridge && npm run typecheck && npm test` — Reqs: Validation
- [ ] 4.3 Verificar que nenhum arquivo de CI foi alterado — Files: nenhum — Done: `git diff --name-only` sem `.github/workflows/` — Verify: `git diff --name-only -- .github/workflows/` vazio — Reqs: Requirement "The change MUST keep the runner and CI unchanged"
- [ ] 4.4 Carregar `self-review` sobre o diff final e registrar métricas antes/depois e exceções — Files: nenhum — Done: relatório com delta de linhas e funções — Verify: saída do `self-review` — Reqs: Validation

## 5. Coordenação com A3

- [ ] 5.1 Se `audit-summary-integrity` já estiver aplicado, confirmar que `audit-summary-contract.test.ts` está no script `test` — Files: nenhum — Done: guarda verde com o arquivo de A3 — Verify: `cd bridge && npm test` — Reqs: Requirement "Writer test of A3 is covered"
- [ ] 5.2 Se alguma tarefa exigir mudança em `.github/workflows/`, parar e pedir aprovação extra antes de editar — Files: nenhum — Done: decisão registrada com o usuário — Verify: nenhum commit ou edição em CI sem aprovação — Reqs: Requirement "The change MUST keep the runner and CI unchanged"