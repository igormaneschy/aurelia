## Context

`scripts/audit-summary.sh` usa um primeiro estágio em awk (linhas 21-55) que emite registros `P`, `M`, `T`, `S` e `K`, agrega com `sort` (linha 55) e depois com um segundo awk (linhas 57-94). Arquivo ilegível é o único caso de erro (linha 15). O writer está em `bridge/` e grava `audit.log` e `audit-enforcement.log`; o harness de `bridge/audit-enforcement.test.ts` já exercita o writer real com `home` temporário.

## Decisions

1. **Cobertura.** Bloco de cobertura com arquivos lidos, primeiro e último timestamp, linhas malformadas e legadas. Arquivo ilegível: erro e código de saída 1, sem totais.
2. **Rotação.** Aviso quando apenas um arquivo é passado e existe irmão `.N` no mesmo diretório. O script não lê diretórios por conta própria.
3. **Legado.** Registro com `enforcement` válido e sem `composition` entra no grupo `legacy`.
4. **Incompatibilidade.** `composition` fora do enum, ou `enforced`/`recorded` sem `rule` ou `tool_name`, entra em `incompatible` com contagem; o valor não é impresso.
5. **Agregados.** Tabela programa × composição com valores de lista fixa e enum; ordem com `LC_ALL=C sort`.
6. **Contrato executado.** `bridge/audit-summary-contract.test.ts` cria um `home` temporário, dispara o writer real com entradas sintéticas (permitidas, `would_block`, `enforced`, legado, valor fora do enum, segredo sintético) e passa os arquivos gerados ao `scripts/audit-summary.sh`. As contagens são comparadas com o esperado. Fixture manual não substitui essa execução.
7. **Coordenação.** Antes de implementar, verificar o estado de `tool-policy-enforcement`; se o formato mudar nesse delta, rebasear esta change sobre o texto final.

## Alternatives considered

- Reescrever o sumário em Go: rejeitado; amplia a superfície sem resolver o drift.
- Usar fixtures estáticas como contrato: rejeitado; não detecta mudança do writer.
- Ler o diretório automaticamente: rejeitado; mistura execuções e exige decisão do operador.

## Testes específicos

- `bridge/audit-summary-contract.test.ts`: writer real → arquivos temporários → script → contagens esperadas por regra, ferramenta, programa e composição.
- `scripts/audit-summary_test.sh`: arquivo ausente retorna código 1 sem totais; rotação irmã gera aviso; legado aparece no grupo `legacy`.
- Teste de privacidade: segredo sintético gerado pelo writer não aparece na saída.

## Risks

- O teste de contrato depende do harness TypeScript; se o writer mudar de módulo, o teste falha, que é o objetivo.
- O aviso de rotação pode ser ruidoso; limitado a um aviso por execução.

## Validação

`sh scripts/audit-summary_test.sh`; `npm test` em `bridge/` (inclui o teste de contrato); `shellcheck` se disponível (registrar ausência); `git diff --check`; `openspec validate audit-summary-integrity --strict`.