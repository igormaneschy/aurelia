## Why

`scripts/audit-summary.sh` (99 linhas, POSIX sh) resume `audit-enforcement.log` e rotações, incluindo contagens por regra, ferramenta, programa e composição. Riscos verificados por leitura:

1. **Contagens parciais sem aviso.** O script só lê os arquivos passados pelo operador; um log rotacionado omitido gera total menor sem indicação (`scripts/audit-summary.sh:15`, `:21-55`).
2. **Drift do writer sem integração.** O writer real está em `bridge/` (testes em `bridge/audit-enforcement.test.ts` e `bridge/audit-redaction.test.ts` gravam `audit.log` e `audit-enforcement.log`; rotação em 5 MB). Nenhum teste alimenta o sumário com a saída do writer, então uma mudança de formato pode zerar contagens sem falhar teste.
3. **Incompatibilidade silenciosa.** Linhas sem `composition` (legado) e valores fora do enum são contados como `-` ou `(invalid)`, sem separar legado de registro novo.

## What Changes

- Sumário reporta cobertura: arquivos lidos, ausentes ou ilegíveis (erro, não silêncio), período, linhas malformadas e legadas.
- Linhas sem `composition` entram no grupo `legacy`; valores fora do enum e registros sem chaves obrigatórias entram em `incompatible`, sem imprimir o valor original.
- Teste de contrato que **executa o writer TypeScript real** com entradas sintéticas e passa os arquivos gerados ao script. Fixture escrita à mão não basta.
- Agregados programa × composição usando somente a lista fixa de programas (ou `other`) e o enum de composição.
- Logs legados são lidos sem alteração.
- Coordenação: não altera `openspec/changes/tool-policy-enforcement/` (delta `bridge-tool-policy`, requisito "Audit record is redacted and reviewable"), que é consumido como contrato.

## Capabilities

### New Capabilities

- `audit-enforcement-summary`: leitura, cobertura, compatibilidade, privacidade e contrato executado com o writer do sumário de auditoria de enforcement.

### Modified Capabilities

Nenhuma. O formato do writer continua definido por `tool-policy-enforcement`.

## Owner e extrações permitidas

- Dono do script: `scripts/audit-summary.sh` e `scripts/audit-summary_test.sh`.
- Dono do teste de contrato: `bridge/audit-summary-contract.test.ts` (novo), no mesmo harness de `bridge/audit-enforcement.test.ts`, que chama o writer real.
- Writer em `bridge/` é somente leitura nesta change; qualquer mudança exige coordenação com `tool-policy-enforcement` antes de implementar.

## Invariantes

- O sumário continua somente leitura, POSIX sh, awk e sort.
- Nenhuma linha bruta, comando, argumento ou caminho aparece na saída.
- Nenhuma contagem é apresentada como total completo quando algum arquivo falhou ao ler.
- O teste de contrato falha se o writer mudar as chaves registradas.

## Non-goals

- Não alterar o writer, o formato de registro nem o enum.
- Não criar exportação para ferramenta externa.
- Não rotacionar nem apagar logs.

## Impact

- Scripts: `scripts/audit-summary.sh`, `scripts/audit-summary_test.sh`.
- Testes: `bridge/audit-summary-contract.test.ts`.
- Operação: o operador vê cobertura e legado explícitos; comandos existentes continuam válidos.