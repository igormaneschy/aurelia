# Design

## Context

Ver proposal.md — Why. `desktop-rune` é o único job macOS de `ci.yml`. O
workflow já possui o idioma de gate de distribuição usado nos uploads de
artefato TUI (`workflow_dispatch || (push && startsWith(github.ref,
'refs/tags/v'))`; a cláusula `release` original foi aposentada na revisão de
2026-12-22, ver Revisão no fim deste arquivo). O seletor (`.github/scripts/ci_scope.py`) e o agregador
(`.github/scripts/ci_required.py`) são contratos inalterados: `desktop-rune`
continua fora do `needs` do `ci-required`.

## Goals / Non-Goals

**Goals:**
- macOS alocado somente em eventos de distribuição e somente quando a
  seleção de impacto escolhe `desktop-rune`.
- Regressão que impossibilite reabrir macOS para desenvolvimento de forma
  silenciosa (cláusula extra, gate removido ou OR no lugar do AND).

**Non-Goals:**
- Alterar `ci_scope.py`, `ci_required.py`, demais jobs, pins, uploads,
  proteções de branch ou o runner local `make validate` (onde
  `desktop-rune` selecionado permanece bloqueante).

## Decisions

- Gate AND no `if` do job: reaproveitar a mesma expressão de eventos dos
  uploads TUI, ANDada com a condição de seleção existente — nenhuma superfície
  de expressão nova; eventos de distribuição continuam exigindo a seleção
  (ci_scope emite mode=full nesses eventos, logo a seleção é sempre verdadeira
  lá; o gate só subtrai pull_request/push de branch).
- Teste de regressão com igualdade da condição completa normalizada
  (`strings.Join(strings.Fields(...))`) em vez de substrings: verificação por
  substring continuaria passando com cláusula OR/AND adicional. Evidência de
  mutação: injetar `|| github.event_name == 'pull_request'` faz o teste
  falhar; restaurar a condição faz passar.
- Alternativa descartada: mover o gate para o job `changes` (seletor) — o
  seletor permanece agnóstico de evento para não quebrar o contrato JSON e o
  runner local, que não tem conceito de evento.

## Risks / Trade-offs

- Falso skip em distribuição → mitigado: workflow_dispatch/tag pushes
  sempre retornam seleção full; o gate nunca os bloqueia. O seletor mantém o
  branch defensivo `release` → full (testado por `TestScopeReleaseTagManual`),
  embora o gatilho correspondente tenha sido aposentado na revisão de
  2026-12-22.
- Deriva futura do contrato (novo evento ou reordenação no `if`) →
  mitigado: a igualdade completa da condição normalizada falha em qualquer
  cláusula adicionada/removida/reordenada; a normalização de espaços impede
  que quebra de linha YAML mascare a mudança.

## Revisão 2026-12-22 — aposentadoria do gatilho `release.published`

Decisão posterior à implementação original, incorporada sem arquivar a
change. O gatilho `release: published` foi aposentado de `ci.yml` e
`gitleaks.yml`: uma release publicada a partir de uma tag `v*` re-executava
os dois workflows ao lado do push da tag que a originou, duplicando a
alocação do runner macOS do `desktop-rune` e os uploads dos quatro artefatos
TUI para o mesmo commit; além disso, o scan gitleaks apresentava
incompatibilidade com o evento `release` (motivo relatado no pedido).

Distribuição passa a ocorrer apenas por push de tag `v*` ou
`workflow_dispatch`. As condições dos gates `desktop-rune` e de upload TUI
perderam a cláusula `github.event_name == 'release'`, com igualdade exata das
condições normalizadas atualizadas em `internal/ciworkflow` e regressão
nomeada `TestReleaseTriggerRetiredFromBothWorkflows` (gatilho `release`
re-adicionado ou cláusula morta fazem os testes falharem). Permanecem
inalterados: filtros de PR/branch, gates `scan` e `ci-required`, pins em
SHA, permissões mínimas, `GITHUB_TOKEN` do gitleaks e a validação local
bloqueante (`make validate`).

`ci_scope.py` permanece inalterado por decisão explícita: o branch
defensivo `release` → seleção completa continua válido e testado, mesmo sem
gatilho correspondente no workflow. Referências normativas alinhadas na
mesma revisão: delta `specs/ci-quality-gates/spec.md` desta change,
`openspec/specs/ci-quality-gates/spec.md` (uploads TUI e concurrency),
`docs/OPERATIONS.md`, `desktop-rune/README.md` e
`.specs/codebase/TESTING.md`. Nenhum arquivo histórico (`archive/`) foi
editado e nenhuma change foi arquivada.