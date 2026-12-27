## 1. Caracterização e coordenação

- [ ] 1.1 Ler `openspec/changes/tool-policy-enforcement/` e registrar a versão do formato usada como contrato.
- [ ] 1.2 Rodar `scripts/audit-summary_test.sh` e `npm test` em `bridge/` na base e registrar o resultado antes da mudança.
- [ ] 1.3 Identificar o ponto de entrada do writer usado por `bridge/audit-enforcement.test.ts`.

## 2. Teste de contrato com o writer real

- [ ] 2.1 Criar `bridge/audit-summary-contract.test.ts` que grava com o writer real em `home` temporário e entradas sintéticas.
- [ ] 2.2 O teste passa os arquivos gerados a `scripts/audit-summary.sh` e compara as contagens com o esperado.
- [ ] 2.3 Garantir que o teste falha quando uma chave registrada muda (teste de sensibilidade).

## 3. Cobertura e rotação

- [ ] 3.1 Editar `scripts/audit-summary.sh` para imprimir o bloco de cobertura.
- [ ] 3.2 Aviso quando apenas um arquivo é passado e existe rotação irmã.
- [ ] 3.3 Testes de rotação e de arquivo ausente com código 1 em `scripts/audit-summary_test.sh`.

## 4. Compatibilidade visível

- [ ] 4.1 Separar o grupo `legacy` e contar `incompatible` sem imprimir o valor original.
- [ ] 4.2 Testes de legado e de valor fora do enum, incluindo pelo writer real.

## 5. Agregados e privacidade

- [ ] 5.1 Tabela programa × composição com valores de lista fixa e enum.
- [ ] 5.2 Teste de privacidade: segredo sintético gerado pelo writer não aparece na saída.

## 6. Validação e revisão

- [ ] 6.1 `sh scripts/audit-summary_test.sh` e `npm test` em `bridge/` verdes; registrar `shellcheck` como disponível ou ausente.
- [ ] 6.2 `git diff --check` limpo e `openspec validate audit-summary-integrity --strict` válido.
- [ ] 6.3 `self-review` sobre o diff final, com métricas antes/depois.
- [ ] 6.4 Confirmar que nenhum arquivo em `openspec/changes/tool-policy-enforcement/` foi alterado.