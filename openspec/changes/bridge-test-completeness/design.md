## Context

`bridge/package.json` define o script `test` como `tsx --test --test-force-exit` seguido de 32 nomes de arquivo explícitos. Não há descoberta por glob. As contagens divergem: CI #140 com 874 testes em 108 arquivos; execução local e CI #139 com 876 em 109. Um `*.test.ts` existe dentro de `bridge/node_modules/@stablelib/base64/` e aparece na busca local. Ainda não é provado que essa é a causa, nem que o runner de CI o executaria. Ver [AUD-03](../../../.specs/project/REVIEW_2026_12_v0.72.1.md). Convenção registrada no ai-memory (página global `profile/testing/use-npm-test-everywhere-and-register-new-test-files-in-bridg.md`): novo arquivo de teste do bridge é registrado em `bridge/package.json`.

## Goals / Non-Goals

**Goals:**
- Falhar automaticamente, com o nome do arquivo, quando um teste de primeiro nível não estiver no script `test`.
- Provar a guarda com um teste negativo sobre fixture sintética.
- Registrar a causa da divergência de contagem antes de qualquer alteração de lista.

**Non-Goals:**
- Não alterar nenhuma contagem esperada, nem fixar contagem global.
- Não trocar a lista manual por glob no script (muda o runner).
- Não mexer em `.github/workflows/` nem no bridge bundle.
- Não reorganizar testes nem tocar código de produção.

## Decisions

1. **Investigação primeiro.** Antes de editar `bridge/package.json`, registrar em `design.md` (seção de achados, via tarefa 1) a causa comprovada: as duas últimas entradas HARD de cada saída e a origem do arquivo extra. Se a causa não for comprovada, a guarda entra do mesmo jeito, porque ela não depende da causa.
2. **Descoberta de primeiro nível.** `readdir` de `bridge/` com `withFileTypes`, mantendo arquivos regulares cujo nome termina em `.test.ts`. Sem recursão, o que exclui `node_modules` e subdiretórios por construção.
3. **Comparação por conjunto.** `descobertos − listados` deve ser vazio. A comparação nunca usa número. Os nomes listados são extraídos do campo `test` de `package.json` por tokenização de espaços.
4. **Dono.** `bridge/test-discovery.test.ts` (novo) contém a função pura de comparação, recebe lista descoberta e lista do script como parâmetros, e os dois testes. Sem módulo de produção. Sem extração.
5. **Ordem de teste.** O teste negativo com fixture sintética é escrito e visto falhar antes da implementação completa da guarda.
6. **Registro.** `test-discovery.test.ts` entra no próprio script `test`, para que a guarda também seja verificada.

**Alternatives considered:**
- Trocar a lista por glob no script (`tsx --test *.test.ts`): rejeitado. Muda o runner e o conjunto executado sem causa comprovada.
- Fixar a contagem esperada (874, 876 ou 32): rejeitado. Quebra a cada teste novo e esconde omissões de mesmo tamanho.

## Risks / Trade-offs

- **Guarda fora da lista**: se não for registrada, nada a detecta. Mitigação: a tarefa 3.2 registra e a tarefa 4.1 confirma o conjunto.
- **Causa não encontrada**: a divergência pode ficar sem explicação. Mitigação: a tarefa 1.3 registra o que foi descartado; a guarda continua valendo.
- **Conflito com A3 em `bridge/package.json`**: merge conflict na mesma linha. Mitigação: a guarda acusa a omissão em qualquer ordem; a coordenação é de merge, não de dependência lógica.
- **Teste de CI**: se o runner de CI precisar de ajuste, parar e pedir aprovação extra (fora deste change).

## Validation

`cd bridge && npm run typecheck && npm test`, a comparação de conjuntos da tarefa 4.1, e `self-review` sobre o diff final com métricas antes/depois.

## Open Questions

Nenhuma bloqueante. O resultado da investigação registra a causa da divergência, mas não muda o requisito nem a guarda.