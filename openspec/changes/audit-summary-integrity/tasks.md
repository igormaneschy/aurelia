## 1. Caracterização e coordenação

- [x] 1.1 Ler `openspec/changes/tool-policy-enforcement/` e registrar o formato usado como contrato. Evidência: o requisito "Audit record is redacted and reviewable" em `specs/bridge-tool-policy/spec.md`; o delta não tem número de versão, e o texto não foi alterado.
- [x] 1.2 Rodar os testes na base antes da mudança. Evidência: exportação limpa de `origin/main` (c510ab0): `npm test` em `bridge/` código 0 sem falhas; `tsc --noEmit` código 0; `scripts/audit-summary_test.sh` código 0.
- [x] 1.3 Identificar o ponto de entrada do writer. Evidência: `installSecurityHook` com `AURELIA_HOME` temporário, como em `bridge/audit-enforcement.test.ts`.

## 2. Teste de contrato com o writer real

- [x] 2.1 Criar `bridge/audit-summary-contract.test.ts`, que grava com o writer real num `home` temporário. Evidência: `npx tsx --test --test-force-exit audit-summary-contract.test.ts` código 0.
- [x] 2.2 O teste passa os arquivos gerados a `scripts/audit-summary.sh` e compara todas as contagens e a cobertura com o esperado. Evidência: teste "counts what the writer recorded...".
- [x] 2.3 Garantir que o teste falha quando uma chave registrada muda. Evidência: dentro do teste, renomear `"rule":` faz o contrato falhar; numa cópia de trabalho fora do repositório, renomear a chave `rule` no writer e acrescentar um programa falso a `AUDIT_PROGRAMS` fez os testes do contrato e da lista falharem.

## 3. Cobertura e rotação

- [x] 3.1 Imprimir o bloco de cobertura. Evidência: linhas `Read:`, `Period:`, `Lines:`, `Legacy:`, `Incompatible:` e `Truncated:` em `scripts/audit-summary.sh`, conferidas pelo teste de shell.
- [x] 3.2 Aviso de rotação quando apenas um arquivo é passado. Evidência: fixture `audit-rotation.log` com irmão `audit-rotation.log.1`; e o teste com apenas a cópia `.1` passada.
- [x] 3.3 Testes de rotação, de arquivo ausente e de diretório com código 1 e sem totais, em `scripts/audit-summary_test.sh`.

## 4. Compatibilidade visível

- [x] 4.1 Separar `legacy` e `incompatible` sem imprimir valores. Evidência: `Legacy:` conta `bash`/`Bash` sem `composition`; `Incompatible:` conta cada registro uma vez, e o valor recebido não aparece na saída.
- [x] 4.2 Testes de legado, valor fora do enum, timestamp inválido, regra ausente, dupla falha e enforcement desconhecido. Evidência: testes do contrato sobre a saída do writer adulterada, e `bridge/testdata/audit-unknown-enforcement.log` no teste de shell.
- [x] 4.3 Leitura que falha depois de emitir registros. Evidência: o teste de shell usa um substituto de awk que emite registros e sai com 2, e um substituto de sort que falha. O awk real é resolvido antes de alterar o PATH, e os substitutos deixam marcadores que o teste confere. Vermelho antes da correção: totais impressos e código 0. Verde depois: código 1 e saída vazia.
- [x] 4.4 Nome `Bash` no writer real. Evidência: teste "counts a block the writer records under the name Bash..." no contrato; a investigação do runtime PI e o follow-up estão em `design.md`, seção "Nome Bash".
- [x] 4.5 Nomes de arquivo com barra invertida e quebra de linha. Evidência: teste "keeps a file name with a backslash and a newline..." no contrato, e a leitura por `ENVIRON` em `scripts/audit-summary.sh`.

## 5. Agregados e privacidade

- [x] 5.1 Tabela programa × composição com valores de lista fixa e enum. Evidência: seção `by program x composition`, conferida pelo teste de contrato.
- [x] 5.2 Teste de privacidade com segredo sintético gerado pelo writer. Evidência: teste "keeps a secret and the working directory out of every summary line".

## 6. Validação e revisão

- [x] 6.1 Suíte de shell e `npm test` em `bridge/`. Evidência: `AUDIT_TEST_TMP=$(mktemp -d) sh scripts/audit-summary_test.sh` código 0; `npm test` em `bridge/` código 0 e executa a mesma suíte (`bridge/audit-summary-contract.test.ts`); `shellcheck` ausente nesta máquina.
- [x] 6.2 `git diff --check` e `openspec validate audit-summary-integrity --strict`. Evidência: ambos código 0.
- [x] 6.3 `self-review` sobre o diff final. Evidência: `quality_diff` código 1 (REVIEW) no arquivo de teste TypeScript. Exceção aceita: o corpo do `describe` em `bridge/audit-summary-contract.test.ts:156` agrupa os casos do writer (78 linhas, CCN 1, cada `it` com no máximo 12 linhas); o arquivo passa de 300 linhas (sinal de revisão) e fica abaixo do limite de 500. Métricas do script de shell medidas à mão e registradas no relatório.
- [x] 6.4 Confirmar que `openspec/changes/tool-policy-enforcement/` não mudou. Evidência: `git status --short -- openspec/changes/tool-policy-enforcement` vazio.
- [x] 6.5 Lista de arquivos do commit e modo `100755` dos substitutos. Evidência: após o commit local, `git ls-files -s` mostra `100755` em `bridge/testdata/audit-fail-awk/awk` e `bridge/testdata/audit-fail-sort/sort`, e o commit contém só os 14 arquivos listados.
