# Design

## Context

Ver proposal.md — Why. `desktop-rune` é o único job macOS de `ci.yml`. O
workflow já possui o idioma de gate de distribuição usado nos uploads de
artefato TUI (`release || workflow_dispatch || (push && startsWith(github.ref,
'refs/tags/v'))`). O seletor (`.github/scripts/ci_scope.py`) e o agregador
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

- Falso skip em distribuição → mitigado: release/workflow_dispatch/tag pushes
  sempre retornam seleção full; o gate nunca os bloqueia.
- Deriva futura do contrato (novo evento ou reordenação no `if`) →
  mitigado: a igualdade completa da condição normalizada falha em qualquer
  cláusula adicionada/removida/reordenada; a normalização de espaços impede
  que quebra de linha YAML mascare a mudança.
