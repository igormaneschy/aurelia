# Design

## Context

Ver proposal.md — Why. Na base v0.69.0 (`9c017f0`), `internal/bridge/compaction.go` tem 309 linhas e `CompactSessionWithEvents` 214 linhas/CCN 22. `forceTransportCleanup` marca `stopping=true`, fecha stdin, mata o processo, fecha streams e espera `done`, mas `finishReader` retorna cedo quando `stopping` está ativo; `Stop` também retorna cedo nesse estado. O `Bridge` fica com `started=true` e um filho morto, então `Ping`/query não iniciam um processo novo. `Bridge` é o dono de `cmd/stdin/done/started/stopping/onDeath/pending`.

## Goals / Non-Goals

**Goals:** tornar aposentadoria de processo idempotente e vinculada ao filho; permitir recuperação no mesmo `Bridge` após limpeza forçada; preservar streams novos e `onDeath` uma vez.

**Non-Goals:** mudar o protocolo de compactação, o tempo de graça de 2 s, a semântica do watchdog ou substituir o processo por outro runtime.

## Decisions

- **Dono único da aposentadoria por filho.** `Stop` e `forceTransportCleanup` reivindicam a mesma transição para o `exec.Cmd` atual; apenas o dono faz `Kill`/`Wait`/reap e publica o reset sob `mu`. Chamadas concorrentes aguardam a conclusão dessa transição, em vez de retornar cedo por `stopping`. O reset limpa `started/cmd/stdin/stopping` somente se o filho ainda for o atual.
- **Leitor antigo é child-scoped.** `finishReader(child)` só aposenta ou notifica quando `b.cmd == child` e o filho não foi retirado por limpeza intencional; se um substituto já foi iniciado, o leitor antigo apenas termina. O reap do filho antigo continua com o dono da limpeza, sem tocar no processo novo nem nos streams novos.
- **onDeath exatamente uma vez e só inesperado.** A morte inesperada reivindica a aposentadoria e invoca o callback uma vez após o reset; limpeza forçada/Stop marcam intenção antes de encerrar e nunca notificam. Alternativa rejeitada: callback dentro de cada caminho de erro (duplica em corrida leitor/Stop).
- **Streams e timeout.** A limpeza fecha apenas os streams pendentes do filho sendo aposentado; o estado limpo permite `Start`/`Execute` criar processo novo. Não adicionar espera de daemon nem retry global.
- **Teste de fronteira.** Criar `internal/bridge/testdata/compact_ignore_cancel.cjs` (mock que ignora `cancel`); adicionar os novos casos em `internal/bridge/compaction_test.go` (novo) ou em `internal/bridge/bridge_test.go` (existente), cobrindo timeout de compactação seguido de `Ping`/query, `Stop` concorrente, `onDeath` único e leitor antigo com substituto ativo. Testes existentes de Stop/OnDeath/FinishReader permanecem regressão.

## Limites estruturais e invariantes

- `internal/bridge/compaction.go` e `bridge.go`: nenhum crescimento de `CompactSessionWithEvents`, `Bridge.execute` ou outros hotspots existentes; novas funções de ciclo de vida no máximo 60 linhas e CCN 15, com helpers extraídos quando passarem do limite.
- Invariante: após retorno de `Stop`/limpeza forçada concorrente, o estado é reiniciável; `onDeath` não corre em encerramento intencional; filho substituto nunca é reapado/limpo por leitor antigo.
- `quality_diff.py 9c017f0` sobre fontes de produção sem REVIEW novo; testes e `testdata` ficam fora do orçamento de produção.

## Risks / Trade-offs

- **[Espera de watcher de cancelamento + limpeza]** → o dono único espera `done` com limite já existente; se o leitor ainda não terminou, o reset não desfaz um filho substituto e o próximo pedido só inicia depois de reivindicar estado limpo.
- **[Corrida leitor vs Stop]** → a reivindicação sob `mu` decide se a morte é inesperada ou intencional; o callback é guardado por `sync.Once`/flag por filho.
- **[Mock ignorando cancel]** → o teste usa o caminho real de graça de 2 s; manter o tempo real evita mascarar regressão, aceitando custo de teste pontual.