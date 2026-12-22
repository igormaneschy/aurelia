# ci-quality-gates Specification

## Purpose

Define os contratos observáveis do CI da Aurelia: verificações mantidas, seleção conservadora por impacto, alvos TUI explícitos e individuais, agregador fail-closed, scan único de segredos, segurança em PRs de fork, revisão humana e migração dos checks obrigatórios sem lacuna ou deadlock.

## Requirements

### Requirement: Workflow surface uses two workflows
O CI SHALL ser definido por exatamente dois workflows no estado final: `ci.yml` para os gates de qualidade e `gitleaks.yml` para o scan de segredos. Após a migração concluída, os workflows dedicados `golangci-lint.yml` e `govulncheck.yml` SHALL NOT existir.

#### Scenario: Final workflow surface
- **WHEN** a migração é concluída e a proteção foi migrada com autorização
- **THEN** apenas `.github/workflows/ci.yml` e `.github/workflows/gitleaks.yml` permanecem no repositório

#### Scenario: Legacy checks during migration
- **WHEN** a migração ainda não concluiu a troca de proteção
- **THEN** os checks legados continuam sendo emitidos e nenhum workflow legado é removido antes da verificação dos novos checks em SHA real

### Requirement: Single lint and vulnerability gate with pinned tools
`ci.yml` SHALL executar um único lint Go com golangci-lint e um único gate de govulncheck, preservando gosec e seu conjunto atual de regras. Toolchains, ferramentas e actions SHALL ter versões fixas; `latest` e versões flutuantes SHALL NOT ser usados. Caches SHALL ter chaves e escopos revisados, sem scripts, segredos, build outputs ou artefatos.

#### Scenario: Single lint
- **WHEN** o gate de lint é selecionado
- **THEN** há uma única execução de golangci-lint com Go 1.27.0 e golangci-lint v2.13.2, ou atualização explicitamente aprovada e compatível, sem job duplicado em outro workflow

#### Scenario: Consolidated security gate
- **WHEN** o gate de segurança é selecionado
- **THEN** gosec com o conjunto atual de regras e um único govulncheck de versão fixa executam, sem job dedicado duplicado de govulncheck

#### Scenario: Tools and cache reviewed
- **WHEN** os workflows são inspecionados estruturalmente
- **THEN** todas as actions e ferramentas instaladas usam versões fixas e cada cache declara chaves por OS, versão da ferramenta e hash do lock correspondente; jobs Go podem incluir `~/go/pkg/mod` e `~/.cache/go-build`, e nenhum cache inclui `desktop-rune/target`, `dist/`, `node_modules`, scripts, segredos ou artefatos

### Requirement: Legacy workflow security hardening preserves required checks
Durante a migração, os três workflows legados `.github/workflows/ci.yml`, `.github/workflows/golangci-lint.yml` e `.github/workflows/govulncheck.yml` SHALL receber somente reforço de segurança: permissões mínimas somente leitura, checkout sem credenciais persistentes e pins SHA/ferramentas alinhados ao `ci-next.yml`. Os 11 checks obrigatórios SHALL preservar ids, nomes, contextos e cobertura, incluindo o `gosec -include` atual.

#### Scenario: Only security hardening is allowed
- **WHEN** um workflow legado é alterado durante a migração
- **THEN** a alteração se limita a permissões mínimas somente leitura, `persist-credentials: false`, pins de action em SHA completo e versões exatas de ferramentas alinhadas ao `ci-next.yml`, preservando os ids, nomes visíveis e contextos dos 11 checks e o conjunto `gosec -include` inalterado

#### Scenario: Structural acceptance of legacy hardening
- **WHEN** os testes estruturais inspecionam os três workflows legados e o `ci-next.yml`
- **THEN** verificam permissões mínimas somente leitura, ausência de permissão de escrita ou segredo de repositório, `persist-credentials: false` em todos os checkouts, todas as actions fixadas em SHA completo, versões exatas iguais às do `ci-next.yml` (Go 1.27.0 no lint; Go 1.27.5 nos demais jobs; golangci-lint v2.13.2; gosec v2.30.0; govulncheck v1.11.0; Node 26.14.0 onde aplicável) e os 11 checks legados com ids, nomes e contextos preservados e `gosec -include` exato; qualquer divergência reprova

#### Scenario: Hardening cannot weaken coverage or change identities
- **WHEN** uma alteração pretende remover, renomear, unir ou pular job legado, remover regra do `gosec -include` ou usar pin diferente do `ci-next.yml`
- **THEN** a validação estrutural reprova e a alteração é bloqueada antes de novo PR interno

### Requirement: Go, bridge, Rune and IPC gates remain
`ci.yml` SHALL manter testes Go com coverage e build, testes `-race` incluindo `internal/bridge`, typecheck/build/test do bridge com verificação de sincronia do bundle, e testes do Rune e do cliente IPC. O job visível `desktop-rune`, único consumidor de runner macOS, SHALL executar somente quando selecionado e em evento de distribuição; pull requests e pushes de branch SHALL NOT alocar macOS. Nenhum gate SHALL usar `continue-on-error`.

#### Scenario: Go gate
- **WHEN** mudanças Go ou de dependências selecionam o gate
- **THEN** testes com coverage, `go test -race` incluindo `./internal/bridge`, relatório de coverage e build executam e qualquer falha reprova

#### Scenario: Bridge gate
- **WHEN** mudanças no bridge, bundle ou dependências selecionam o gate
- **THEN** typecheck, build, testes do bridge e verificação de sincronia do bundle executam e qualquer divergência reprova

#### Scenario: Rune and IPC gate
- **WHEN** mudanças no Rune, IPC ou dependências correspondentes selecionam o gate
- **THEN** os testes Rust do Rune e do crate IPC executam no job visível `desktop-rune` somente quando o job é selecionado e o evento é de distribuição (workflow_dispatch ou push em `refs/tags/v*`); em pull requests e pushes de branch o job é pulado sem alocar runner macOS; falha desse check visível reprova o próprio job, sem bloquear o `ci-required` (não obrigatório)

### Requirement: Conservative impact selection
`ci.yml` SHALL selecionar jobs por impacto com regras conservadoras, sem filtro de paths que impeça o workflow de iniciar. A seleção SHALL cobrir docs-only, dependências compartilhadas, IPC Rust e manifests Cargo, arquivos embarcados, renomes, deleções, diff incompleto ou desconhecido e mudanças no próprio CI; incerteza SHALL resultar em execução completa.

#### Scenario: Docs-only
- **WHEN** o diff contém somente documentação não embarcada e não altera o próprio CI
- **THEN** apenas o scan e o agregador `ci-required` são exigidos e os jobs de código são explicitamente pulados

#### Scenario: Shared inputs, IPC and embedded files
- **WHEN** o diff altera dependências compartilhadas, IPC, arquivos embarcados, renomes ou deleções
- **THEN** todos os jobs cujas entradas podem ser afetadas são selecionados, incluindo ambos os lados de IPC e a sincronia do bundle

#### Scenario: IPC Rust and Cargo manifests
- **WHEN** o diff altera `desktop-rune/crates/aurelia-ipc/**`, `desktop-rune/Cargo.toml`, `desktop-rune/crates/aurelia-ipc/Cargo.toml` ou `desktop-rune/Cargo.lock`
- **THEN** Go `test-build` e `desktop-rune` são sempre selecionados, além de qualquer outro bucket afetado

#### Scenario: Incomplete, unknown or own CI diff
- **WHEN** o diff está incompleto, não pode ser calculado, contém status desconhecido ou altera workflows ou scripts de CI
- **THEN** a seleção é `full` e todos os jobs e os quatro alvos TUI explícitos são executados

#### Scenario: Release, tag or manual
- **WHEN** o evento é release, tag ou execução manual
- **THEN** a execução é sempre completa, sem seleção por impacto

### Requirement: Explicit TUI target jobs and release uploads
O CI SHALL definir quatro jobs TUI explícitos, com ids e nomes visíveis distintos e estáveis por alvo (linux/darwin × amd64/arm64), usando lógica comum de build. Cada alvo SHALL ter resultado individual observável. Artefatos TUI SHALL ser enviados somente em tag ou execução manual; em PR e push da `main` os alvos selecionados compilam sem upload.

#### Scenario: TUI in PR or main push
- **WHEN** a seleção exige TUI em PR ou push da `main`
- **THEN** os quatro jobs explícitos compilam e nenhum artefato é enviado

#### Scenario: TUI in tag or manual
- **WHEN** a execução é tag ou manual
- **THEN** os quatro jobs explícitos compilam e os artefatos são enviados

#### Scenario: TUI not selected
- **WHEN** a seleção não exige TUI
- **THEN** os quatro jobs TUI são pulados explicitamente e nenhum artefato é enviado

#### Scenario: Missing or duplicate TUI target contract
- **WHEN** os workflows e testes estruturais são inspecionados
- **THEN** ids, nomes visíveis e pares de alvo dos quatro jobs TUI são únicos e completos, todos usam a mesma lógica comum, e ausência ou duplicação de alvo reprova a validação estrutural

### Requirement: Fail-closed ci-required aggregator
`ci-required` SHALL executar em toda execução de `ci.yml`, inclusive após falha ou cancelamento de jobs. Ele SHALL aprovar somente com seleção válida, jobs bloqueantes do perfil em `success` e os quatro resultados TUI individuais em `success`. `next-desktop-rune`/`desktop-rune` é visível/condicional, mas não bloqueante e fora do `needs`/perfil. Seleção inválida, skip indevido, falha ou cancelamento de job bloqueante do perfil, ou resultado TUI ausente, duplicado ou não-success SHALL reprovar.

#### Scenario: Success
- **WHEN** a seleção é válida e todos os jobs bloqueantes esperados terminam com sucesso e jobs não esperados ficam skip
- **THEN** `ci-required` termina com sucesso

#### Scenario: Selection failure
- **WHEN** o job de seleção falha ou produz saída inválida
- **THEN** `ci-required` executa e termina com falha

#### Scenario: Undue skip, failure or cancellation
- **WHEN** um job bloqueante esperado é pulado, falha ou é cancelado
- **THEN** `ci-required` termina com falha

#### Scenario: Non-blocking Rune unavailable or cancelled
- **WHEN** o job visível/condicional `next-desktop-rune` ou `desktop-rune` é cancelado, falha ou fica indisponível por capacidade de runner macOS
- **THEN** `ci-required` não depende desse resultado e aprova quando a seleção é válida e todos os jobs bloqueantes do perfil e os quatro resultados TUI esperados estão em `success`

#### Scenario: Missing or duplicate individual TUI result
- **WHEN** a seleção espera TUI e um dos quatro resultados TUI individuais no `needs` falta, está duplicado no contrato ou não é `success`
- **THEN** `ci-required` termina com falha mesmo que os outros alvos tenham sucesso

### Requirement: Separate always-on secret scan
`gitleaks.yml` SHALL manter o único job `scan`, sempre executado em todos os eventos suportados, independente da seleção por impacto, com `fetch-depth: 0` e `GITHUB_TOKEN` fornecido pelo GitHub. O scan SHALL permanecer separado de `ci-required` e ser obrigatório na proteção final; nenhum outro workflow SHALL definir um job `scan`.

#### Scenario: Scan always runs
- **WHEN** qualquer evento suportado ocorre, inclusive docs-only
- **THEN** o job `scan` executa e publica seu resultado

#### Scenario: Single scan identity
- **WHEN** todos os workflows são inspecionados
- **THEN** somente `gitleaks.yml` define o job `scan` e os workflows de qualidade não emitem outro contexto `scan`

#### Scenario: Scan failure
- **WHEN** o gitleaks detecta segredo ou falha ao executar
- **THEN** o check `scan` reprova sem depender de `ci-required`

### Requirement: Concurrency cancels only stale PR runs
Os workflows SHALL cancelar execuções obsoletas somente em `pull_request`, agrupando pela mesma PR. Pushes na `main`, tags e execuções manuais SHALL NOT ser cancelados por uma execução mais nova.

#### Scenario: New commit on a PR
- **WHEN** uma PR recebe um novo commit enquanto a execução anterior está em andamento
- **THEN** a execução anterior da mesma PR é cancelada

#### Scenario: New main push or tag run
- **WHEN** uma nova execução inicia para `main`, tag ou manual
- **THEN** a execução em andamento não é cancelada pela execução mais nova

### Requirement: Staged migration uses unique next- identities
Durante a migração, o workflow temporário `ci-next.yml` SHALL definir todo job provisório com id e nome visível prefixados `next-`, exceto `ci-required`. O `ci-required` SHALL referenciar no `needs` os ids dos jobs bloqueantes do perfil, exceto `next-desktop-rune`/`desktop-rune` (visível/condicional, não bloqueante); evidências SHALL identificar checks por workflow + nome + SHA. O cleanup SHALL remover legados e renomear jobs no mesmo passo sem reutilizar nomes provisórios ou colidir contextos.

#### Scenario: Staging identities
- **WHEN** `ci-next.yml` executa ao lado dos workflows legados
- **THEN** todo job provisório, exceto `ci-required`, tem id e nome visível com prefixo `next-`, sem id ou nome visível duplicado entre workflows

#### Scenario: Evidence identity
- **WHEN** resultados de checks são registrados
- **THEN** cada check é identificado por workflow + nome visível + SHA, distinguindo os jobs `next-` provisórios dos checks legados no mesmo SHA

#### Scenario: Cleanup transition
- **WHEN** `ci.yml` final substitui `ci-next.yml` e os workflows legados são removidos no mesmo cleanup
- **THEN** o id e nome `ci-required` persistem, os ids finais substituem os `next-*` e não há id ou nome visível duplicado nos dois workflows restantes

### Requirement: Fork and untrusted checkout safety
PRs de fork SHALL usar `pull_request` e nunca `pull_request_target`, com token mínimo somente leitura, sem segredos de repositório, credenciais persistentes ou escrita. Conteúdo e checkout não confiáveis SHALL ser tratados como somente leitura, sem elevação. A permissão de criar forks é separada da execução de CI em PRs de fork, e a migração SHALL ficar bloqueada se a segurança não puder ser verificada, sem afirmá-la verificada.

#### Scenario: Fork PR
- **WHEN** uma PR de fork executa os workflows
- **THEN** o token é mínimo e somente leitura, nenhum segredo de repositório é exposto e nenhum step recebe permissão de escrita, elevação ou credenciais persistentes

#### Scenario: Untrusted checkout
- **WHEN** o código da PR é obtido no runner
- **THEN** nenhuma credencial é persistida no checkout, o checkout não confiável é tratado como somente leitura e o código não é executado com token privilegiado

#### Scenario: Unverifiable security blocks migration
- **WHEN** a segurança de PRs de fork ou de checkout não confiável não puder ser verificada
- **THEN** a migração permanece bloqueada, sem troca de proteção, e a segurança não é afirmada como verificada

#### Scenario: Own CI changed
- **WHEN** a PR altera workflows ou scripts de CI
- **THEN** a seleção é completa e a aprovação continua dependendo do resultado fail-closed de `ci-required` e da proteção de `scan`

#### Scenario: Legacy workflow hardening safety
- **WHEN** os três workflows legados são endurecidos para execução segura de PRs
- **THEN** todos os checkouts usam `persist-credentials: false`, as permissões são mínimas somente leitura e nenhum segredo de repositório, escrita ou elevação é introduzido

### Requirement: Human review and preservation of protection settings
CODEOWNERS sozinho SHALL NOT ser garantia de aprovação. Toda mudança em workflows ou scripts de CI SHALL exigir revisão humana explícita registrada antes do merge para o SHA final exato, renovada após qualquer mudança; aprovação de SHA anterior SHALL NOT cobrir o SHA final. Regras de revisão e `enforce_admins` SHALL ser verificados e preservados antes, depois e no rollback, sem alteração sem autorização específica.

#### Scenario: CI change review
- **WHEN** uma PR altera `.github/**` ou scripts de seleção, agregação ou build TUI
- **THEN** aprovação humana explícita de mantenedor é registrada antes do merge, e a presença em CODEOWNERS não é aceita como prova de aprovação

#### Scenario: Final SHA review and renewal
- **WHEN** uma PR de CI recebe aprovação humana e depois recebe novo commit ou mudança
- **THEN** a aprovação válida é a registrada para o SHA final revisado e renovada após a mudança; aprovação de SHA anterior (como PR #110 em 76d6493 para o final 4eb40a2) não é suficiente e bloqueia merge e promoção

#### Scenario: Local opt-out is not GitHub authorization
- **WHEN** apenas o opt-out local `opencode.allowDirectMain` existe
- **THEN** ele não autoriza proteção, revisão, promoção ou bypass no GitHub, e as regras de proteção e revisão do GitHub permanecem exigidas

#### Scenario: Protection settings preserved
- **WHEN** a migração ou a troca de proteção é preparada ou aplicada
- **THEN** regras de revisão existentes, exigências de code owner e `enforce_admins` são verificados antes e depois e permanecem preservados, salvo autorização específica em contrário

#### Scenario: Rollback preserves review settings
- **WHEN** o rollback é executado
- **THEN** regras de revisão e `enforce_admins` são verificados e restaurados junto com os checks obrigatórios

### Requirement: Skip policy conflict requires explicit approval
A regra atual `_rules/verify-ci-before-merge.md` exige todos os checks verdes. Até aprovação explícita separada de uma exceção restrita a skips de jobs não obrigatórios declarados pelo seletor, a migração SHALL NOT habilitar ou avançar skips; checks obrigatórios e legados SHALL sempre executar e estar verdes; a regra existente SHALL NOT ser modificada.

#### Scenario: Blocked before approval
- **WHEN** a migração pretendesse introduzir ou avançar comportamento de skip
- **THEN** a migração para até aprovação explícita separada registrada e a regra existente permanece inalterada

#### Scenario: Approved scope
- **WHEN** a exceção é aprovada explicitamente
- **THEN** somente jobs não obrigatórios declarados pelo seletor podem ficar skip; checks obrigatórios e os 11 legados nunca são pulados e precisam estar verdes

#### Scenario: Required or legacy skip
- **WHEN** qualquer check obrigatório ou legado é pulado, fica pendente ou não termina em sucesso
- **THEN** o merge e o avanço da migração permanecem bloqueados pela regra vigente

### Requirement: Migration without gaps or deadlock
A migração SHALL preservar os 11 checks legados até os novos serem aprovados em SHA real e usar `ci-required` + `scan` somente com autorização separada, sem bypass. Promoção, troca de proteção e cleanup SHALL ser bloqueados sem evidência completa e aprovação humana no SHA final; reativação de workflow/regra pausada exige autorização própria, e a migração SHALL bloquear se a segurança de fork/checkout não for verificável. O rollback restaura checks, revisão e `enforce_admins`.

#### Scenario: Migration order
- **WHEN** a change é implementada
- **THEN** implementação e regressão locais são concluídas antes de abrir novo PR interno; os checks legados continuam disponíveis com ids, nomes e cobertura preservados enquanto os novos checks executam com identidades `next-` e são verificados em SHA real de PR interno, sem deadlock dos checks obrigatórios

#### Scenario: Reactivation gate before live evidence
- **WHEN** qualquer evidência live da migração for planejada
- **THEN** qualquer reativação de workflow/regra pausada exige autorização explícita separada registrada antes dessa evidência, nada é reativado durante a migração e a evidência live usa exclusivamente PRs internos do próprio repositório

#### Scenario: Protection switch
- **WHEN** a evidência completa no SHA final exato do novo PR interno está registrada e a autorização explícita específica e separada é concedida
- **THEN** a proteção passa a exigir `ci-required` e `scan`, sem bypass, preservando regras de revisão e `enforce_admins`, e sem remover os checks legados antes dessa troca

#### Scenario: Promotion blocked without evidence
- **WHEN** promoção, troca de proteção ou cleanup é tentado sem evidência completa no SHA final exato do novo PR interno, ou com evidência parcial, obsoleta ou de outro SHA, ou com aprovação humana apenas de SHA anterior (PR #110 em 76d6493 não cobre o final 4eb40a2)
- **THEN** a promoção permanece bloqueada, sem alteração de proteção e sem cleanup

#### Scenario: Separate reactivation
- **WHEN** a reativação de qualquer workflow ou regra pausada é considerada
- **THEN** há autorização explícita separada da troca de proteção, com evidência do estado anterior, e nada é reativado sem essa autorização

#### Scenario: Rollback
- **WHEN** um problema é detectado durante a migração
- **THEN** proteção, regras de revisão, `enforce_admins` e workflows anteriores são restaurados antes da remoção definitiva, mantendo a cobertura legada e sem bypass

### Requirement: Evidence and structural validation
Antes da promoção, a validação SHALL registrar evidência reproduzível no SHA final do novo PR interno: cobertura equivalente, checks verdes por workflow + nome + SHA, jobs/runner e caminho crítico. Testes estruturais SHALL verificar workflows, pins, seleção conservadora, alvos TUI explícitos, agregador fail-closed e reforço de segurança dos três legados. Evidência ausente, parcial, obsoleta ou de outro SHA SHALL bloquear a promoção; nenhum ganho não medido SHALL ser afirmado.

#### Scenario: Recorded evidence
- **WHEN** a evidência de validação é registrada
- **THEN** inclui SHA real, mapa workflow + nome + SHA dos checks novos e legados, jobs/runner e parede observados, sem afirmar ganho não medido ou ganho mínimo

#### Scenario: Complete evidence precondition
- **WHEN** a promoção é avaliada
- **THEN** o registro contém o SHA final exato do novo PR interno, mapa workflow + nome + SHA dos 11 checks legados e novos checks verdes, resultados locais de implementação/regressão concluídos antes do PR, contagem de jobs/runner e parede observados, aprovação humana registrada para esse mesmo SHA final e renovada após qualquer mudança, e limitações explícitas; qualquer campo ausente, parcial ou de outro SHA bloqueia a promoção

#### Scenario: Stale approval or mismatched evidence blocks promotion
- **WHEN** a evidência ou aprovação humana pertence a SHA anterior (por exemplo a aprovação do PR #110 em 76d6493 para o SHA final 4eb40a2)
- **THEN** a promoção, a troca de proteção e o cleanup permanecem bloqueados

#### Scenario: Structural tests
- **WHEN** os testes estruturais executam
- **THEN** verificam dois workflows finais, prefixos `next-` do staging, unicidade de ids/nomes, `scan` único, quatro jobs TUI explícitos com alvos únicos e lógica comum, ausência/duplicação de alvo, agregador com resultados TUI individuais, fixtures de IPC Rust/manifests, permissões de fork, revisão/proteção, reforço de segurança dos três workflows legados com permissões mínimas, `persist-credentials: false`, pins SHA/ferramentas alinhados ao `ci-next.yml`, 11 checks e `gosec -include` preservados, e cenários fail-closed
