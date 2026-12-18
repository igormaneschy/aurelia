# Proposal

## Why

O CI atual distribui as verificações em quatro workflows (`ci.yml`, `gitleaks.yml`, `golangci-lint.yml`, `govulncheck.yml`) e repete lint e govulncheck em jobs dedicados. Em 5 pushes completos de 27/11/2026, foram 55 jobs, 433,8 s de runner em média por execução contra 137,8 s de parede; o `test-build` foi o caminho crítico em 5/5. Remover os jobs dedicados de golangci-lint (31,4 s) e govulncheck (39,6 s) economizaria 71 s, cerca de 16,4% do runner, sem ganho de parede medido e sem representar economia financeira garantida; nenhum ganho mínimo de parede ou financeiro é afirmado. O histórico não cobre o `desktop-rune` em macOS, adicionado depois.

Hoje há 11 contextos obrigatórios na proteção da `main` (lint, security, bridge-typecheck, test-build, 4 shards de tui-build, golangci, govulncheck e scan; `desktop-rune` não é obrigatório) e o fork está desativado pela configuração do GitHub. A otimização precisa reduzir trabalho redundante sem trocar a garantia de cobertura por seleção frágil, não pode deixar lacuna ou deadlock durante a migração e precisa falhar fechada quando a seleção ou os alvos TUI explícitos não puderem ser comprovados. A regra `_rules/verify-ci-before-merge.md` exige hoje todos os checks verdes; a política de skips de jobs não obrigatórios conflita com essa regra e só pode avançar após aprovação explícita separada, sem modificar a regra.

## What Changes

- Consolidar o estado final em **dois workflows**: `ci.yml` e `gitleaks.yml`; remover os workflows dedicados `golangci-lint.yml` e `govulncheck.yml` somente ao final da migração.
- Durante a migração, adicionar um **quinto workflow temporário** `ci-next.yml`; todos os jobs provisórios terão **ids e nomes visíveis prefixados `next-`**, exceto `ci-required`; `scan` permanece único em `gitleaks.yml`. Evidências identificam checks por workflow + nome + SHA, e o cleanup substitui os legados sem colisão de contextos.
- Manter **um lint** (`golangci-lint`, hoje Go 1.27.0 e v2.13.2) e **um govulncheck**, preservando o **gosec**, os testes Go com coverage e o build; `-race` passa a incluir `internal/bridge`.
- Manter typecheck, build, testes e verificação de sincronia do bundle TypeScript/JavaScript; manter testes do Rune e do cliente IPC.
- Executar os **quatro jobs TUI explícitos** (linux/darwin × amd64/arm64), com ids/nomes estáveis, lógica comum e resultados individuais observáveis no `needs`; seleção condicional e upload de artefatos somente em release/tag/manual.
- Selecionar jobs por uma **matriz de impacto conservadora**: docs-only, dependências compartilhadas, IPC (incluindo IPC Rust e manifests Cargo, que sempre selecionam Go `test-build` + `desktop-rune`), arquivos embarcados, renomes/deleções, diff incompleto/desconhecido e mudanças no próprio CI. Release/tag/manual executam sempre a cobertura completa.
- Adicionar `ci-required` sempre executado e **fail-closed**: seleção inválida, skip indevido, falha, cancelamento ou ausência/duplicação de resultado de qualquer alvo TUI explícito reprovam. Manter `scan` (gitleaks) sempre executado, separado e único.
- Aplicar cancelamento de execuções obsoletas **somente em PR**; pushes na `main`, tags, releases e execuções manuais não são cancelados.
- Revisar pins de ferramentas/actions e chaves de cache; executar PRs de fork sem segredos ou elevação, com checkout não confiável tratado como somente leitura.
- Verificar e preservar as regras de revisão e `enforce_admins` antes, depois e no rollback; CODEOWNERS não garante aprovação, então mudanças de CI exigem revisão humana explícita registrada, sem alterar regras sem autorização.
- Migrar sem lacuna: preservar os 11 checks legados até os novos serem verificados em um SHA real, com rollback, evidências por workflow + nome + SHA e autorizações separadas para reativação (gate explícito antes de evidência live) e para a troca da proteção para `ci-required` + `scan`, sem bypass. A migração fica bloqueada até aprovação explícita separada da política de skips restrita aos jobs não obrigatórios declarados pelo seletor, nunca aos checks obrigatórios ou legados.
- **BREAKING (operacional, somente após autorização):** a proteção da `main` passa a exigir `ci-required` e `scan` em vez dos 11 contextos legados.

## Capabilities

### New Capabilities

- `ci-quality-gates`: comportamento do CI de qualidade — seleção conservadora por impacto, alvos TUI explícitos e individuais, agregação fail-closed, scan de segredos, gates de Go/bridge/Rune/TUI, segurança em PRs de fork, revisão humana e migração de checks obrigatórios.

### Modified Capabilities

## Impact

- Workflows: `.github/workflows/ci.yml`, `.github/workflows/gitleaks.yml`; staging temporário `.github/workflows/ci-next.yml`; remoção futura de `golangci-lint.yml` e `govulncheck.yml`.
- Scripts e testes: `.github/scripts/ci_scope.py`, `.github/scripts/ci_required.py`, `.github/scripts/build_tui.sh`, testes em `internal/ciworkflow`.
- Documentação operacional (`docs/OPERATIONS.md`, `.specs/codebase/`, `desktop-rune/README.md`) e eventual alinhamento de `make race`.
- Configuração externa do GitHub (proteção de branch, regras de revisão, `enforce_admins`, forks) fora do repositório: somente leitura no planejamento; qualquer alteração exige autorização explícita e evidência em SHA real.
- Nenhuma mudança de código de aplicação, protocolo, deploy ou versão nesta change; nenhuma alteração de regras agora; nenhum ganho de parede ou financeiro é prometido.
