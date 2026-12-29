## Context

`scripts/audit-summary.sh` (POSIX sh, awk, sort) lê `audit-enforcement.log` e cópias rotacionadas e imprime contagens. O writer está em `bridge/index.ts` (`logAudit`, `installSecurityHook`); o harness de `bridge/audit-enforcement.test.ts` já o exercita com `AURELIA_HOME` temporário. O writer é somente leitura nesta change.

## Decisions

1. **Cobertura.** O sumário informa os arquivos lidos pelo nome-base, o período, linhas lidas e malformadas, legado, incompatíveis e truncados. Diretórios e arquivos não regulares são recusados. Arquivo ilegível ou leitura que falha: código 1 e nenhum total.
2. **Rotação.** O aviso de irmão rotacionado só existe quando um único arquivo é passado: um `.1` não passado, ou uma cópia `.N` cujo arquivo atual não foi passado. Com vários arquivos não há checagem; o operador passa a série completa.
3. **Legado.** Registro `enforced` ou `recorded` de `bash` ou `Bash` sem `composition`. Ver "Nome Bash" abaixo.
4. **Incompatíveis.** Cada registro conta no máximo uma vez como `incompatible`. Um registro `enforced`/`recorded` com `timestamp` inválido, `rule` ou `tool_name` ausente, ou `composition` fora do enum continua nos totais da seção e nas linhas de regra, ferramenta e programa (`(none)` quando a regra ou ferramenta falta; `other` para nome fora da lista). Só sai da tabela de composição quando a composição está fora do enum. Um `enforcement` presente com valor desconhecido não tem seção possível, então fica fora de todas. Sem a chave `enforcement`, é chamada permitida e é lido normalmente. A regra é essa porque um bloqueio conhecido não pode sumir do total, e um writer futuro com um novo valor de composição não pode subtrair bloqueios.
5. **Período.** Cobre todo registro lido com timestamp válido, inclusive os que ficam fora das seções (enforcement desconhecido). Descreve a cobertura do que foi lido, não dos totais.
6. **Listas fixas.** `programs` vem de `AUDIT_PROGRAMS`, `tools` das chaves de `ENTRIES` em `bridge/tool-policy-map.ts`, `rules` dos literais de regra e `compositions` do tipo `CompositionShape`. Ferramentas `memory_*` aparecem como `memory_*`; qualquer outro nome fora da lista aparece como `other`.
7. **Nomes de arquivo.** Nomes e aviso entram no awk por `ENVIRON`, não por `-v`, porque `-v` interpreta escapes de barra invertida. Caracteres de controle (\001-\037, \177) viram `?`, então um nome com quebra de linha não forja linhas de saída.
8. **Leitura que falha.** A marca `Z` é acrescentada pelo shell só quando o awk do primeiro estágio sai com 0: `{ awk ... && printf 'Z\n'; } | sort`. O segundo estágio imprime somente com `Z`. Não se usa `END { print "Z" }`: o gawk, ao não abrir um arquivo, só avisa, roda `END` e sai com 2 no fim, e o código do pipeline é o do último comando.
9. **Contrato e suíte.** `bridge/audit-summary-contract.test.ts` grava com o writer real e roda o script. O mesmo arquivo roda `scripts/audit-summary_test.sh` com `spawnSync` sob `sh` e sob `/bin/dash` (quando existe), a partir de outro diretório, com `AUDIT_TEST_TMP` numa pasta temporária criada e removida pelo teste. O job de CI que roda `npm test` em `bridge/` cobre assim o teste de shell, sem mudança de workflow. Comando manual: `AUDIT_TEST_TMP=$(mktemp -d) sh scripts/audit-summary_test.sh`; `npm test` em `bridge/` também executa esse teste.
10. **Coordenação.** `openspec/changes/tool-policy-enforcement/` não é alterado.

## Nome `Bash` (evidência e follow-up)

- O hook recebe `ctx.toolCall.name`. O writer grava `program` e `composition` só quando esse nome é `"bash"` (`bridge/index.ts`, `installSecurityHook`).
- A ferramenta de shell do PI SDK se chama `bash`: `bridge/node_modules/@earendil-works/pi-coding-agent/dist/core/tools/bash.js` define `name: "bash"`, e `tools/index.js` a registra com `case "bash"`. `translateToolName` em `bridge/index.ts` converte o nome configurado `Bash` em `bash` ao montar a allowlist. No bridge, testes enviam `Bash` pelo hook em `cron-cli-policy.test.ts` e `session.test.ts`; `long-session-telemetry.test.ts` usa `Bash` só como nome de telemetria, fora do hook.
- Conclusão: o runtime PI emite `bash`. `Bash` não vem dele, mas pode chegar ao hook por testes ou por nomes de compatibilidade. Não foi verificado se o SDK rejeita nomes não registrados.
- Consequência: um `Bash` bloqueado entra como legado, com programa `-`. O sumário deixa isso visível sem alterar o writer.
- **Follow-up (não feito aqui; writer somente leitura):** gravar `program` e `composition` também para `Bash`, ou normalizar o nome antes do registro. Exige coordenação com `tool-policy-enforcement`.

## Limites

- Os testes de lista reconhecem só literais de regra escritos diretamente (`hardDecision("...")`, `softDecision("...")`, `rule: "..."`, `code: "..."`). Código de regra montado dinamicamente não é visto.
- A lista de ferramentas reconhece só chaves sem hífen no formato `nome: { cls:` de `tool-policy-map.ts`.
- Programa fora de `AUDIT_PROGRAMS` aparece como `other` (por exemplo `rm`). A linha de regra continua mostrando o código da regra, então o motivo do bloqueio não se perde.
- O aviso de rotação não cobre vários arquivos.
- Linha descartada pelo writer acima de 16 KB não deixa marca no arquivo.
- Verificado com o awk do macOS (BSD) e com `/bin/dash`. mawk e gawk não estão instalados nesta máquina e não foram testados.

## Saída alterada

- Linhas novas: `Read:`, `Legacy:`, `Incompatible:`, `Truncated:`, `Warning:` (condicional) e `by program x composition` (condicional).
- Removidas: as linhas `-` e `(invalid)` da tabela de composição.
- Programa fora da lista passa de nome para `other`.
- Totais: sem mudança nas fixtures pré-existentes em relação ao script de `c510ab0`; as diferenças de linha estão listadas acima.

## Testes

- `bridge/audit-summary-contract.test.ts`: contrato com o writer real; sensibilidade (renomear chave); privacidade; legado (inclusive `Bash`); incompatível; timestamp inválido; regra ausente; dupla falha; nome com barra invertida e quebra de linha; listas contra as fontes; suíte de shell sob sh e dash.
- `scripts/audit-summary_test.sh`: fixtures; rotação; arquivo ausente e diretório; legado; incompatíveis; enforcement desconhecido; falhas de leitura e de ordenação com substitutos de awk e sort. Os substitutos deixam um marcador que o teste confere, e o awk real é resolvido antes de alterar o PATH. Comando manual: `AUDIT_TEST_TMP=$(mktemp -d) sh scripts/audit-summary_test.sh`.

## Alternativas consideradas

- Reescrever em Go: rejeitado; amplia a superfície sem resolver o drift.
- Fixture escrita à mão como contrato: rejeitado; não detecta mudança do writer.
- Ler diretórios automaticamente: rejeitado; mistura execuções e exige decisão do operador.

## Validação no NAS (v0.73.3)

- Publicado na v0.73.3 (PR #150, tag `v0.73.3`). Após o deploy, o script foi executado no NAS sobre o log real `audit-enforcement.log` com o `awk` do sistema (mawk): 78 registros lidos, 68 legados, 0 malformados, 0 incompatíveis, 0 truncados. Código 0.
- Arquivo inexistente: código 1, saída padrão vazia e sem totais. Em stderr: `audit-summary: cannot read <arquivo>`.
- Aviso de rotação não exercitado no NAS: não havia cópia rotacionada do log no momento da validação. O comportamento é coberto pelos testes de shell (tarefa 3.2).
