# Roadmap da Aurelia

**27/12/2026 · base v0.72.1 (`721a1da`) · Desktop Rune no Mac e Telegram, daemon no NAS.**

## Lote 5 · long-task-continuity — concluído e arquivado (v0.76.0, PR #161, validação NAS, 16/16)

**Status:** concluído e arquivado em 30/12/2026 — v0.76.0 (PR #161), validação NAS, 16/16 tarefas. Change arquivada: [long-task-continuity](../../openspec/changes/archive/2026-12-30-long-task-continuity/proposal.md) (tarefas em [tasks.md](../../openspec/changes/archive/2026-12-30-long-task-continuity/tasks.md)).

Histórico do planejamento (30/12/2026): base `origin/main` `4488060`; plano versionado com autorização de Igor. Na altura, só planejamento: nenhuma implementação, dependência, versão, CHANGELOG, deploy ou consulta ao NAS.

| Fase | Escopo e critério de saída |
|---|---|
| 1 | **LT1 — progresso passivo.** Sem `steer` nem aviso por contagem em 20, 50, 100 ou limiar configurado; contagem visível em `/status`. Detecção de loop, watchdog e cancelamento mantidos. Saída: testes de regressão para execuções produtivas. |
| 2 | **LT2 — teto de segurança configurável.** Padrão 120 min no lugar do limite fixo de 30 min, com validação na carga; watchdog de idle mantido dentro do teto. |
| 3 | **LT3/LT4 — refinamento.** Reduzir falsos loops (leitura de arquivos distintos) e feedback temporizado de baixo ruído. |

O PI SDK continua dono da execução; Aurelia só observa, avisa e cancela pelos mecanismos existentes (`decisions/no-planning-mode-or-orchestrator.md`). A contagem de ferramentas deixa de ser gatilho; o snapshot e o evento `loop_detected` de `decisions/0016-tool-monitoring-gaps.md` permanecem.

## Prioridades e critérios de conclusão

O ciclo anterior (v0.65.3–v0.69.0) foi encerrado e arquivado. A tabela define a ordem vigente do ciclo aprovado a partir da auditoria; as linhas 1–3 foram entregues em v0.70.0 e arquivadas, a linha 4 (AUR-005) foi concluída em 17/12/2026 e arquivada (sem release), a linha 5 (bridge-session-lifecycle, AUR-103) e o follow-up `bridge-cancel-and-telegram-feedback` foram concluídos e arquivados em 17/12/2026 na base v0.70.1 (`9cbdfcb`), sem deploy do bump/CI (CI ausente), e as linhas 5.1 e 6–9 foram concluídas e arquivadas entre 20/12/2026 e 22/12/2026, com numeração e ordem inalteradas, todas contidas na release v0.70.9. A prioridade `ci-workflow-optimization` (linha 5.1, planejamento aprovado em 17/12/2026 na base `b7f8426`), inserida imediatamente antes da linha 6 (AUR-108), foi implementada e arquivada em 20/12/2026. A revisão final do CI — aposentadoria do gatilho `release.published` em `ci.yml`/`gitleaks.yml` ([desktop-rune-distribution-gate](../../openspec/changes/archive/2026-12-22-desktop-rune-distribution-gate/tasks.md)) — entrou pós-release v0.70.9 via PR #125 (`f299113`); a v0.71.0 foi a primeira release com a superfície de gatilhos `{pull_request, push, workflow_dispatch}`: o push da tag `v0.71.0` disparou `ci` (com `desktop-rune` de distribuição selecionado e enfileirado no runner macOS; `ci-required` verde) e `gitleaks` verde, sem gatilho `release.published`. A ressalva da AUR-103 permanece: o cancelamento de stats não foi diretamente provado live. Os itens AUR-101–AUR-108 são achados estáticos da auditoria aprovada — reproduzíveis por testes — e não são apresentados como incidentes de produção sem evidência operacional própria. O ciclo 1–9 (incluída a linha 5.1) está concluído e arquivado; permanecem as pendências externas de `desktop-improvements` (5.5/7.5) e o backlog não agendado.

| Ordem | Prioridade | OpenSpec | Escopo e critério de saída |
|---|---|---|---|
| ~~1~~ | ~~P1~~ | ~~[bridge-process-recovery](../../openspec/changes/archive/2026-12-16-bridge-process-recovery/tasks.md)~~ | ~~AUR-101. Recuperação do processo após limpeza forçada da compactação: `forceTransportCleanup`/`finishReader` repõem estado reiniciável; Stop concorrente é idempotente, `onDeath` é chamado uma única vez apenas na morte inesperada e zero vezes em Stop/limpeza intencional (conforme delta da spec), e leitor antigo não derruba processo novo; novo Ping/query sem reiniciar o daemon.~~ **✅ v0.70.0** |
| ~~2~~ | ~~P1~~ | ~~[cron-memory-boundary](../../openspec/changes/archive/2026-12-16-cron-memory-boundary/tasks.md)~~ | ~~AUR-102. Remover `MEMORY.md`/`*.md` duráveis do system prompt de cron; preservar persona, playbook intencional e arquivos.~~ **✅ v0.70.0** |
| ~~3~~ | ~~P2~~ | ~~[continuity-correctness](../../openspec/changes/archive/2026-12-16-continuity-correctness/tasks.md)~~ | ~~AUR-104/105/106 (P2) e AUR-107 (P3: `/status` DM com DefaultCWD igual a `/memory`, sem herança de grupo). Ramo ativo vs `firstAssistantOrder` global, janela 64/1MiB truncada inconclusiva/unknown, snapshot `before` por turno Telegram concorrente e cache/reconexão/eventos obsoletos/cancelamento-falha no Rune.~~ **✅ v0.70.0** |
| ~~4~~ | ~~P2~~ | ~~[runtime-performance-baseline](../../openspec/changes/archive/2026-12-17-runtime-performance-baseline/tasks.md)~~ | ~~AUR-005. Medição 24–48 h concluída (8/8 tarefas), com agregados sem dados pessoais de tentativas, falhas e latência da chamada `GetSessionStats` por tentativa — não do turno. Arquivada em 17/12/2026; sem release. Não inventar dados nem otimizar antes de evidência posterior.~~ **✅ 17/12** |
| ~~5~~ | ~~P2~~ | ~~[bridge-session-lifecycle](../../openspec/changes/archive/2026-12-17-bridge-session-lifecycle/tasks.md)~~ | ~~AUR-103. Implementada na feature `feature/bridge-session-lifecycle` (`2ded4dc`, 18/18 tarefas) e arquivada em 17/12/2026 com sync das specs; cancelamento de stats não diretamente provado live. Timeout Go de 15 s de `get-session-stats` com cancelamento assíncrono sem aguardar ack; impedir trabalho novo, descartar resultado tardio e liberar recursos após etapa PI não abortável; validar `piSessionLock`, sem cache.~~ **✅ v0.70.1** |
| ~~—~~ | ~~—~~ | ~~[bridge-cancel-and-telegram-feedback](../../openspec/changes/archive/2026-12-17-bridge-cancel-and-telegram-feedback/tasks.md)~~ | ~~Follow-up de AUR-103 (prioridade não atribuída; não altera a ordem 5–9). Base `2ded4dc`. Coalescer cancelamentos concorrentes watcher/proxy por alvo e instância/geração sem falso sucesso e com deadlines individuais; distinguir aborto intencional correlacionado de falha real no PI com um terminal/cleanup e recuperação; tratar reação de confirmação ✅/`REACTION_INVALID` 400 de forma opcional, não bloqueante e redigida, preservando falhas reais. Arquivado em 17/12/2026 com sync das specs.~~ **✅ v0.70.1** |
| ~~5.1~~ | ~~—~~ | ~~[ci-workflow-optimization](../../openspec/changes/archive/2026-12-20-ci-workflow-optimization/tasks.md)~~ | ~~Próxima prioridade antes da linha 6 (AUR-108), sem alterar a numeração nem a ordem 6–9. Planejamento somente, aprovado em 17/12/2026 na base `b7f8426`: consolidar CI em `ci.yml` + `gitleaks.yml`, seleção conservadora por impacto, `ci-required` fail-closed, scan sempre ativo e migração sem lacuna/deadlock com autorizações separadas; sem prometer ganhos de parede ou financeiros.~~ **✅ v0.70.9** |
| ~~6~~ | ~~P3~~ | ~~[continuity-read-efficiency](../../openspec/changes/archive/2026-12-20-continuity-read-efficiency/tasks.md)~~ | ~~AUR-108. Medir o scan pré-turno de continuidade; otimização somente com evidência.~~ **✅ v0.70.9** |
| ~~7~~ | ~~P3~~ | ~~[rune-state-decomposition](../../openspec/changes/archive/2026-12-21-rune-state-decomposition/tasks.md)~~ | ~~Separar `apply_bridge` (547 linhas, CCN 174) em estado/sessões/fila/eventos, preservando os contratos da base após continuity-correctness (AUR-106/107).~~ **✅ v0.70.9** |
| ~~8~~ | ~~P3~~ | ~~[bridge-responsibility-split](../../openspec/changes/archive/2026-12-22-bridge-responsibility-split/tasks.md)~~ | ~~Separar `handleQuery` (603 linhas, CCN 80) preservando protocolo, PI SDK externo e banner/createRequire; base após continuity-correctness.~~ **✅ v0.70.9** |
| ~~9~~ | ~~P3~~ | ~~[telegram-command-boundaries](../../openspec/changes/archive/2026-12-22-telegram-command-boundaries/tasks.md)~~ | ~~Separar `commands.go` (2042 linhas) por domínio preservando eventos e assinaturas da base após continuity-correctness (AUR-106/107).~~ **✅ v0.70.9** |

**Execução:** após as entregas 1–4 (linhas 1–3 em v0.70.0 e linha 4 concluída/arquivada em 17/12/2026, sem release), a linha 5 e o follow-up `bridge-cancel-and-telegram-feedback` foram concluídos e arquivados em 17/12/2026 na base v0.70.1 (`9cbdfcb`), com a ressalva de que o cancelamento de stats da AUR-103 não foi diretamente provado live e sem deploy do bump/CI (CI ausente); a prioridade [ci-workflow-optimization](../../openspec/changes/archive/2026-12-20-ci-workflow-optimization/tasks.md) (linha 5.1) foi implementada e arquivada em 20/12/2026 e as linhas 6–9 foram concluídas e arquivadas entre 20/12/2026 e 22/12/2026, sem renumerar nem reordenar, todas contidas em v0.70.9; a revisão final de gatilhos ([desktop-rune-distribution-gate](../../openspec/changes/archive/2026-12-22-desktop-rune-distribution-gate/tasks.md)) entrou pós-release via PR #125 (`f299113`), com a nova superfície de gatilhos verificada no push da tag v0.71.0 (ci com desktop-rune de distribuição selecionado e gitleaks; sem release.published). As extrações 7–9 são estruturais e preservam os contratos estabilizados por continuity-correctness (AUR-106/107, v0.70.0). A linha 4 (AUR-005) verificou os limites estruturais contra a base v0.70.0 (`33234ff`), tem 8/8 tarefas com medição concluída e foi arquivada em 17/12/2026; a base `33234ff` aplica-se somente a AUR-005. As changes das linhas 5.1 e 6–9 foram concluídas segundo os critérios próprios registrados em seus `tasks.md`/`design.md` (testes de regressão, `openspec validate <name> --strict` e limites estruturais medidos contra `9c017f0` quando assim definidos), com tarefas marcadas e specs sincronizadas. Para Go/bridge, cumprir a validação do daemon no NAS e a promoção descritas em `AGENTS.md`; para o cliente, testar no Mac contra esse daemon. Não promover com falhas de validação.

**Ciclo encerrado e pendências externas:** `desktop-improvements` permanece ativo apenas para as pendências externas **5.5** e **7.5** (validação Gatekeeper em Mac limpo e distribuição externa do Rune quando houver Developer ID); o aceite funcional 7.1–7.4 foi concluído. Arquivar apenas após fechar ou transferir formalmente essas pendências; não bloquear o uso pessoal.

**Estado pós-v0.72.0 (27/12/2026):** `cron-in-topic-activation` e `tool-policy-enforcement` entraram em `main` via PR #137 (`ea20b78`, tag `v0.72.0`); `cron-in-topic-activation` foi sincronizado e arquivado em 27/12/2026 (`openspec/changes/archive/2026-12-27-cron-in-topic-activation/`); `tool-policy-enforcement` permanece ativo. Prioridades vigentes, nesta ordem, sem prazo nem aprovação registrados:
1. **Revisão da allowlist do stage 1** de `tool-policy-enforcement` (precondição da task 4.5): revisar uma amostra representativa dos `would_block` registrados em observação e classificar as composições encontradas. O resultado é insumo para a decisão da etapa 2, não aprovação dela.
2. **Enforcement stage 2** (`soft_rules_enforced: true`, task 4.5 de `tool-policy-enforcement`): só depois da revisão do item 1 e com OK explícito de Igor. Nenhuma aprovação da etapa 2 foi registrada. Rollback: `false` e restart.
3. **Pendências externas de `desktop-improvements` (5.5/7.5)**: validação Gatekeeper em Mac limpo e distribuição externa do Rune, dependentes de Developer ID. Não bloqueiam o uso pessoal nem os itens 1–2.

**Fase 4 — somente backlog, sem implementação agendada:** Long-flow UX v2, favoritos/histórico de `/cwd` e Multi-SDK condicionado à necessidade demonstrada de outro motor. Fases B–D de Multi-SDK permanecem adiadas; a fase A foi removida em 08/11/2026. Nenhuma otimização de runtime é agendada antes da medição AUR-108 e de evidência posterior à baseline AUR-005.

## Lote 4 — planejamento 29/12/2026 (proposto; implementação não aprovada)

Base: `origin/main` `7b00415`. Branch de planejamento: `docs/roadmap-lote-4`. Lote só de documentação: nenhuma implementação, dependência, versão, CHANGELOG, deploy, consulta ao NAS ou edição de memória.

**Origem:** pedido do dono do projeto em 29/12/2026: respostas em voz pt-BR, cards mais ricos e alertas proativos. Cada item tem change própria, proposta e não aprovada.

**Preservado:** todo o histórico acima. A decisão de 09/12/2026 (`decisions/aurelia-autonomia-prd-descartado.md`, ai-memory) continua válida para o PRD de autonomia e para as changes `personal-email-watch` e `personal-connectors`: nenhuma delas é aprovada, retomada ou reaproveitada. A change de alertas cita essa decisão e começa do zero. Motivo da rejeição, declarado pelo dono em 29/12/2026: ele queria testar antes o uso de e-mail via MCP.

**Ordem proposta (sem aprovação):** a investigação do Rune que deixa de mostrar resultados de segundo plano vem primeiro. Ela já está nos follow-ups do Lote 3 e não tem change nova. Depois, as três changes abaixo, nesta ordem.

| Ordem | Prioridade | OpenSpec | Escopo e critério de saída |
|---|---|---|---|
| L4-0 | P2 (proposta) | sem change nova; follow-up do Lote 3 sobre o Rune que deixa de mostrar resultados de segundo plano | Investigar por que o Rune não atualiza após horas aberto e ocluso. Hipóteses do follow-up, nenhuma confirmada. Critério: causa reproduzida ou descartada com evidência. |
| L4-1 | P2 (proposta) | [telegram-voice-replies](../../openspec/changes/telegram-voice-replies/proposal.md) | Resposta em voz pt-BR, por pedido, sempre junto do texto; falha de voz não bloqueia o texto. Tamanho M. Primeira tarefa: amostras para escolha do provedor. |
| L4-2 | P2 (entregue na v0.75.0) | [telegram-rich-messages](../../openspec/changes/archive/2026-12-30-telegram-rich-messages/proposal.md) | Mensagens ricas com fallback HTML registrado e sem duplicidade. Tamanho M. Primeira tarefa: gate de viabilidade do `Bot.Raw`. Drafts ficam fora. |
| L4-3 | P2/P3 (proposta) | [proactive-alerts](../../openspec/changes/proactive-alerts/proposal.md) | Avisos proativos em fases. Fase 0: piloto com grant por ferramenta sobre a entrada MCP de agenda existente (`cron-mcp-tool-grants`, depois de v0.73.5) e um job de cron aprovado, se os gates passarem (inclui lista final só com `mcp`). Fase 1: leitura determinística. Fases 2 a 4 só com aprovação. Tamanho L. |
| ~~L4-3b~~ | ~~P2 (proposta)~~ | ~~[cron-mcp-tool-grants](../../openspec/changes/archive/2026-12-29-cron-mcp-tool-grants/proposal.md)~~ | ~~Grant de MCP por ferramenta para jobs de cron, aplicado pelo bridge. Vem logo depois de v0.73.5 e é pré-requisito do piloto L4-3. Tamanho M.~~ |
| L4-3c | P2 (proposta) | [cron-approval-notice](../../openspec/changes/archive/2026-12-29-cron-approval-notice/proposal.md) | Aviso ao dono quando um job devido não roda porque a aprovação deixou de valer (S.1 de `cron-mcp-tool-grants`). Tamanho S. |

**Estado:** L4-2 (telegram-rich-messages) entregue na v0.75.0, com validação ao vivo parcial (itens abertos no arquivo); as demais changes não estão aprovadas. A execução depende de aprovação do dono do projeto.

## Lote 3 — planejamento 27/12/2026 (base v0.72.1 `721a1da`)

Base: tag `v0.72.1` (`721a1da`, merge da PR #140). Branch de planejamento: `feature/plan-operational-reliability`. Lote de documentação: nenhuma implementação, commit, deploy, consulta ao NAS ou edição de memória. Relatório dos nove achados: [REVIEW_2026_12_v0.72.1.md](REVIEW_2026_12_v0.72.1.md) (complementa [REVIEW_2026_12.md](REVIEW_2026_12.md), que permanece inalterado).

**Preservado:** todo o histórico acima; o Rune externo (`desktop-improvements` 5.5/7.5, dependentes de Developer ID) fica fora deste lote; `tool-policy-enforcement` permanece ativo, sem alteração do seu delta.

**Ordem A1 → A5 (prioridade, sem dependência entre itens).** A5 tem proposta e tarefas abertas, sem implementação, e não depende de A1–A4: tocam arquivos distintos. O único ponto compartilhado é `bridge/package.json`, onde A3 e A4 registram testes; a ordem de merge deve ser coordenada, e a guarda de A4 acusa a omissão em qualquer ordem.

| Ordem | Prioridade | OpenSpec | Escopo e critério de saída |
|---|---|---|---|
| ~~A1~~ | ~~P1~~ | ~~[cron-transient-cwd-recovery](../../openspec/changes/archive/2026-12-28-cron-transient-cwd-recovery/tasks.md)~~ | ~~AUD-01. Indisponibilidade transitória comprovada do cwd aprovado: nenhuma execução fora do cwd, grant preservado só nesse caso, `definition_hash` e `policy_hash` revalidados antes de executar, uma tentativa por tick. Mudança de definição ou de política efetiva continua revogando.~~ **✅ v0.73.1** |
| ~~A2~~ | ~~P2~~ | ~~[session-resume-recovery](../../openspec/changes/archive/2026-12-29-session-resume-recovery/tasks.md)~~ | ~~AUD-04. Erro tipado de `get-session-stats`; `/new` somente para sessão não retomável (`missing`); sem `/new` nem retry para erro de protocolo; superfícies em `cmd/aurelia` e `cmdUsage` do Telegram; sem apagar histórico.~~ **✅ v0.73.2** |
| ~~A3~~ | ~~P2~~ | ~~[audit-summary-integrity](../../openspec/changes/archive/2026-12-29-audit-summary-integrity/tasks.md)~~ | ~~AUD-02. Cobertura explícita, rotação, legado e incompatibilidade visíveis, agregados programa × composição sem dados sensíveis e teste que executa o writer TypeScript real com entradas sintéticas.~~ **✅ v0.73.3** |
| ~~A4~~ | ~~P2~~ | ~~[bridge-test-completeness](../../openspec/changes/archive/2026-12-29-bridge-test-completeness/tasks.md)~~ | ~~AUD-03. Investigar a divergência de contagem de testes do bridge (CI 874/108 × local 876/109) e a lista manual de `bridge/package.json`. Sem alteração de contagem antes da causa. Guarda automática de omissão e teste negativo.~~ **✅ v0.73.4** Tarefas 1.1 e 6.6 seguem abertas (ver follow-ups). |
| ~~A5~~ | P2/P3 | ~~[runtime-isolation-regressions](../../openspec/changes/archive/2026-12-29-runtime-isolation-regressions/tasks.md)~~ | ~~AUD-06 e AUD-09 (escopo de chat e redação de `slog.Any`); AUD-07 fica fora deste change.~~ Entregue na v0.73.5 (PR #155, merge `4d69063`). Tarefas 3.4, 4.3, 6.1, 7.7 e 7.8 seguem abertas. |

**Pré-requisito da validação live do A1 concluído em 28/12/2026:** [harden-nas-deploy](../../openspec/changes/archive/2026-12-28-harden-nas-deploy/tasks.md) foi validado no NAS e publicado na v0.73.0. A [especificação de segurança do deploy](../../openspec/specs/nas-deploy-safety/spec.md) define as verificações de atividade, os backups, a troca atômica e o rollback manual. O A1 foi validado com o fluxo endurecido e publicado na v0.73.1; a change foi arquivada em 28/12/2026 ([cron-transient-cwd-recovery](../../openspec/changes/archive/2026-12-28-cron-transient-cwd-recovery/tasks.md)) e as requirements foram sincronizadas em [cron-runtime-resilience](../../openspec/specs/cron-runtime-resilience/spec.md) e [cron-execution-authorization](../../openspec/specs/cron-execution-authorization/spec.md). A ordem A1 → A5 permanece inalterada.

**A2 concluído em 29/12/2026:** PR #148 (merge `45482af`) publicou a v0.73.2 com a change [session-resume-recovery](../../openspec/changes/archive/2026-12-29-session-resume-recovery/tasks.md), arquivada em 29/12/2026. A validação live no NAS foi feita por Igor no Telegram e, no Rune, pelo agente via agent-desktop (`/usage`); os casos de falha foram cobertos por testes automatizados, sem provocá-los no NAS. As requirements foram sincronizadas em [pi-sdk-bridge](../../openspec/specs/pi-sdk-bridge/spec.md) (ADDED: falhas de estatísticas tipadas e classificadas) e na nova spec [session-recovery-guidance](../../openspec/specs/session-recovery-guidance/spec.md). A ordem A1 → A5 permanece inalterada.

**A3 concluído em 29/12/2026:** PR #150 (merge `2f687a4`) publicou a v0.73.3 com a change [audit-summary-integrity](../../openspec/changes/archive/2026-12-29-audit-summary-integrity/tasks.md), arquivada em 29/12/2026 e sincronizada na nova spec [audit-enforcement-summary](../../openspec/specs/audit-enforcement-summary/spec.md). Validada no NAS sobre o log real (78 registros, 68 legados).

**A4 concluído em 29/12/2026:** PR #152 (merge `c0b1efb`, sobre `e26e73f`) publicou a v0.73.4 (PI SDK 1.12.0, protobufjs 7.6.6 e correção do health-check de cron). A change [bridge-test-completeness](../../openspec/changes/archive/2026-12-29-bridge-test-completeness/tasks.md) foi arquivada em 29/12/2026 e sincronizada na nova spec [bridge-test-discovery](../../openspec/specs/bridge-test-discovery/spec.md) e em [cron-runtime-resilience](../../openspec/specs/cron-runtime-resilience/spec.md) (ADDED). As tarefas 1.1 (causa da divergência de contagem) e 6.6 (desativação de `once`) seguem abertas. **A5 é o próximo item.**

**A5 concluído em 29/12/2026:** PR #155 (merge `4d69063`, sobre `0046dfa`) publicou a v0.73.5, com a tag anotada `v0.73.5` apontando para o commit de merge. A change [runtime-isolation-regressions](../../openspec/changes/archive/2026-12-29-runtime-isolation-regressions/tasks.md) foi arquivada e sincronizada em cinco specs novas (ADDED): bridge-empty-tool-allowlist, bridge-session-log-paths, cron-grant-isolation, observability-log-redaction e pipeline-chat-scope-isolation. As tarefas 3.4, 4.3, 6.1, 7.7 e 7.8 seguem abertas: não foram provadas nesta entrega (6.1 inclui golangci-lint, que tem um errcheck pré-existente em `internal/bridge/compaction.go`).

**Follow-up de planejamento (sem código):** o `EnsureBridge` instala as dependências do bridge sem lockfile, então um deploy ou um primeiro start pega versões transitivas não revisadas e pode falhar quando o registry está inconsistente (ocorreu no CI de 29/12/2026 com `@aws-sdk/nested-clients`). Avaliar publicar o lockfile e usar `npm ci`.

**Follow-up de testes (sem código):** o `npm test` do bridge usa `--test-force-exit`, e uma execução de 29/12/2026 reportou 932 de 975 casos com saída 0, sem o bloco de `cron-mcp-policy.test.ts`. Avaliar um contador mínimo no script ou remover a flag.

**v0.74.0 entregue em 29/12/2026:** PR #157 (merge `cffefe4`, sobre `728b7c0`) publicou a v0.74.0, com a tag anotada `v0.74.0` no commit de merge. As changes [cron-mcp-tool-grants](../../openspec/changes/archive/2026-12-29-cron-mcp-tool-grants/tasks.md) e [cron-approval-notice](../../openspec/changes/archive/2026-12-29-cron-approval-notice/tasks.md) foram arquivadas e sincronizadas nas specs de mesmo nome. A validação real no Rune e no Telegram cobriu o privado; as tarefas não validadas seguem abertas nos arquivos. **O piloto de avisos proativos (L4-3) começa agora.**

**Entregue na v0.75.1 (30/12/2026):** espaçamento entre parágrafos em mensagens ricas, lista junto da frase que a introduz, guia de tabelas no chat com a flag ligada, e um log por envio rico com superfície e contagens. Validação ao vivo no chat do Telegram: uma resposta rica com título, dois parágrafos e lista; uma comparação com células curtas e explicações em lista; uma resposta curta que continuou clássica. O log do daemon registrou dois envios de superfície chat, sem recusa, limite de taxa, envio incerto ou pânico.

**Entregue na v0.75.0:** `feature/ping-busy-cause` (commit `a922630`) mantém a causa de ocupação em `Ping` quando o prazo termina antes da nova tentativa; o teste de `Ping` sem prazo deixou de depender do tempo de partida do processo filho.

**Próximos itens, nesta ordem:**
1. Rune (em andamento): um pedido de histórico que falha deixa o chat em "Carregando histórico…" e bloqueia envios; uma resposta pode ficar invisível até recarregar o chat. Distinto do item de segundo plano acima. Causa provável: `desktop-rune/src/bridge.rs`, que não limpa `loading_chat` quando o pedido falha.
2. Testes do bridge sob `--test-force-exit`: ver o follow-up de testes acima.
3. Dependências do bridge sem lockfile: ver o follow-up de planejamento acima.
4. Resposta em voz pt-BR: [telegram-voice-replies](../../openspec/changes/telegram-voice-replies/proposal.md) (L4-1).
5. **Tamanho de build do desktop-rune:** cada worktree gera um diretório `target` de cerca de 3,6 GB, com debug info completa, e nada o limpa. Avaliar um diretório `target` compartilhado e um perfil de desenvolvimento com menos debug info, medido antes de adotar.

**B — Consolidação seletiva (proposta, não aprovada):** extrações de URL (`isBlockedWebFetchURL`, `bridge/index.ts:1637`, CCN 20), de auditoria (caminho de escrita de enforcement em `bridge/index.ts`), de cron (`prepareJobRequest` 39 e `runCronCLI` 37, medidos pela auditoria) e de bootstrap (`bootstrapApp` 51), além de atualizar a documentação de arquitetura para as extrações feitas. Cada extração depende de testes de caracterização existentes.

**C — UX (proposta, não aprovada):** favoritos e histórico de `/cwd`; long-flow UX v2; continuidade Rune ↔ Telegram; recuperação e handoff, com a orientação de A2 ampliada somente com evidência de uso.

**D — Autonomia supervisionada (proposta, não aprovada):** aprovação contextual; validação pós-execução; sensores de cron (condições observadas antes do disparo); avaliação em sandbox. Nenhum item está autorizado; cada um depende de decisão de Igor.

**Stage 2 pendente:** `tool-policy-enforcement` task 4.5 (`soft_rules_enforced: true`) continua sem aprovação. Pré-condições: revisar uma amostra de `would_block` e classificar as composições, usando a cobertura do sumário de A3 como fonte, e obter OK explícito de Igor. Nenhuma aprovação registrada. Rollback: `false` e restart.

**Follow-ups registrados (sem ID novo; decisão de Igor pendente):**

- `query start` log (`bridge/query.ts:165`) imprime o caminho completo de `resume`; a v0.73.3 cobriu só os logs de falha e de rotação.
- Rune deixou de mostrar resultados de segundo plano após mais de duas horas aberto e ocluso (mensagens e histórico faltando até reabrir; o daemon já tinha respondido). Hipóteses não confirmadas: sem redesenho enquanto ocluso, App Nap, `reconnect_pending`. "conectado" reflete só o ping de início, e o Rune não mantém arquivo de log.
- Um job `once` é desativado em qualquer falha antes do início, mesmo transitória (`internal/cron/scheduler.go:207-209`).
- Falha de `npm install` deixa a árvore do bridge mista até o próximo start.
- O modelo padrão `kimi-k2-thinking` não está no catálogo.
- `scripts/sync-pi-sdk.sh` não move o pin de desenvolvimento de `pi-agent-core`.
- `aurelia.service` registra a saída com código 143 como falha em cada parada normal (falta `SuccessExitStatus`).
- `errcheck` em `internal/bridge/compaction.go:128`: reportado por `golangci-lint run ./...` localmente, não pelo CI.
- O writer de auditoria registra programa e composição só para `bash`, não para `Bash` (ver a seção "Nome `Bash`" do [design arquivado](../../openspec/changes/archive/2026-12-29-audit-summary-integrity/design.md)).
- Ponteiro de sessão na primeira mensagem: adiado em 29/12/2026; retomar se surgir outro caso. A proposta existe só em branch local e não é referenciada aqui.
- Regras soft: só 10 dos 78 registros reais trazem composição até agora; a decisão de enforcement (Stage 2) precisa de mais dados.

**Memória (AUD-08):** páginas desatualizadas devem ser corrigidas por Igor pelo fluxo do ai-memory; este lote não escreve memória.
## Lote 2 — planejamento 22/12/2026 (base `f299113`)

Lote planejado na base `f299113` (main); itens 1–3 implementados, validados e arquivados em v0.71.0, e o item 4 (`continuity-scan-investigation`) concluído e arquivado em 22/12/2026 (sem release). A auditoria de código e a evidência operacional de 22/12/2026 (`9c017f0..f299113`, 74 commits) estão em [REVIEW_2026_12.md](REVIEW_2026_12.md). Os itens 1–3 são achados estáticos e hipóteses da auditoria aprovada — reproduzíveis por testes/leitura de código —, não incidentes; o item 4 é investigação apenas. O backlog não agendado e as pendências externas de `desktop-improvements` (5.5/7.5) permanecem inalterados.

| Ordem | Prioridade | OpenSpec | Escopo e critério de saída |
|---|---|---|---|
| ~~1~~ | ~~P2~~ | ~~[localrun-lifecycle-synchronization](../../openspec/changes/archive/2026-12-22-localrun-lifecycle-synchronization/tasks.md)~~ | ~~AUR-110/111. Três lacunas de sincronização estrutural em `localrun.Manager` (achados estáticos verificados na base `f299113`): `requestCancel` escreve `cancelRequested` fora do lock (`internal/localrun/run.go:96-109`); `finalize` fecha o sinal terminal antes do bookkeeping `m.complete`; `Start` faz `wg.Add(1)` após `m.mu.Unlock()` (`internal/localrun/manager.go`). Donos: `Run.requestCancel`, `Manager.finalize`/`Manager.Start`. Saída: testes determinísticos + stress `-race -count=20`; causa plausível do flake de CI `TestManagerRetention` (20x locais OK, sem causa comprovada).~~ **✅ v0.71.0** |
| ~~2~~ | ~~P2~~ | ~~[rune-reconnect-epoch-guard](../../openspec/changes/archive/2026-12-22-rune-reconnect-epoch-guard/tasks.md)~~ | ~~AUR-109. Rune pode exibir "NAS · offline" obsoleto pós-reconexão: `accepts_epoch` aceita eventos `Conn` de epoch anterior quando `online=false` (terceiro disjuntivo, `desktop-rune/src/state_reconnect.rs:75`) — hipótese não testada que contradiz o contrato testado "Stale Rune events cannot affect a newer run or item". Saída: epoch como critério único de recência, ramo obsoleto de `apply_conn` no-op, três testes determinísticos; sem mudança de protocolo IPC.~~ **✅ v0.71.0** |
| ~~3~~ | ~~P2/P3~~ | ~~[telegram-activity-and-error-safety](../../openspec/changes/archive/2026-12-22-telegram-activity-and-error-safety/tasks.md)~~ | ~~AUR-112 (P2): `startChatActionLoop` não verifica `done` antes de cada `Notify` (`internal/telegram/activity.go:15-47`) — causa plausível do flake de CI `TestChatActionLoop_SendsRepeatedNotificationsUntilStopped` (20x locais OK, sem causa comprovada). AUR-113 (P3, achado estático): `handleCommand` loga com `RedactSecrets` mas envia erro cru ao usuário (`internal/telegram/commands_match.go:298-301`). Saída: verificação de parada no laço + `redactedCommandErrorText`; testes com gate determinístico e `-race`.~~ **✅ v0.71.0** |
| ~~4~~ | ~~—~~ | ~~[continuity-scan-investigation](../../openspec/changes/archive/2026-12-22-continuity-scan-investigation/tasks.md)~~ | ~~AUR-114. Investigação apenas: verificar a semântica das flags do scan pré-turno no código (`internal/memorycontext/continuity.go`; emissão em `internal/telegram/continuity_notice.go:68`) e a correlação segura somente agregada — sem logs crus nem identificadores —, com janela UTC half-open válida e `N >= 100` para percentis (`docs/OBSERVABILITY.md`, `scripts/scan_window.py`). Sem otimização, cache, coleta nova ou consulta nova ao NAS; a janela 22/12 (`N=27`) é amostra insuficiente — sem evidência para otimizar.~~ **✅ 22/12 (sem release)** |

## Entregas de referência

- v0.55.6–v0.59.3: integridade e recuperação de sessão, aprovação e resiliência do cron, contexto e observabilidade da [revisão de novembro](REVIEW_2026_11.md). A instrumentação e a medição do AUR-005 foram concluídas (8/8 tarefas); a change foi arquivada em 17/12/2026 ([runtime-performance-baseline](../../openspec/changes/archive/2026-12-17-runtime-performance-baseline/tasks.md), sem release).
- v0.60.0–v0.63.0: paridade inicial e melhorias do desktop (PR #107). A evidência da interface Tauri é histórica.
- v0.64.0–v0.64.1: [downloads](../../openspec/specs/desktop-file-downloads/spec.md), intenção explícita e persistência de cartões (PRs #108 e #109).
- v0.65.0–v0.65.2: tópicos por grupo no Telegram, Rune como cliente principal, retirada do Tauri e PI SDK 1.9.1.
- Ciclo encerrado em 16/12/2026 (changes arquivadas em `openspec/changes/archive/2026-12-16-*`):
  - [desktop-download-integrity](../../openspec/changes/archive/2026-12-16-desktop-download-integrity/tasks.md) e [telegram-renderer-concurrency](../../openspec/changes/archive/2026-12-16-telegram-renderer-concurrency/tasks.md) — integridade de downloads e formatação concorrente.
  - [message-delivery-reliability](../../openspec/changes/archive/2026-12-16-message-delivery-reliability/tasks.md) e [desktop-rune-session-reliability](../../openspec/changes/archive/2026-12-16-desktop-rune-session-reliability/tasks.md) — entrega/recuperação e sessões independentes no Rune.
  - [runtime-observability-corrections](../../openspec/changes/archive/2026-12-16-runtime-observability-corrections/tasks.md) — métricas de cron, entrega separada e onboarding recuperável (v0.68.0).
  - [cross-surface-continuity](../../openspec/changes/archive/2026-12-16-cross-surface-continuity/tasks.md) — retomada visível Telegram ↔ Rune (v0.69.0).
  - [desktop-improvements](../../openspec/changes/desktop-improvements/tasks.md) — ativo; aceitação funcional 7.1–7.4 concluída e pendências externas 5.5/7.5.
- v0.70.0 — entregas 1–3 (changes arquivadas em `openspec/changes/archive/2026-12-16-*`):
  - [bridge-process-recovery](../../openspec/changes/archive/2026-12-16-bridge-process-recovery/tasks.md) — AUR-101: recuperação do bridge após compactação forçada sem reiniciar o daemon.
  - [cron-memory-boundary](../../openspec/changes/archive/2026-12-16-cron-memory-boundary/tasks.md) — AUR-102: cron sem injeção de memória durável legada; persona e playbook preservados.
  - [continuity-correctness](../../openspec/changes/archive/2026-12-16-continuity-correctness/tasks.md) — AUR-104–107: evidência no ramo ativo/janela inconclusiva, snapshot por turno no Telegram, `/status` DM com `DefaultCWD` de `/memory` e reconexão/eventos/cancelamento no Rune.
- v0.70.1 — entrega da linha 5 e follow-up de AUR-103 (changes arquivadas em `openspec/changes/archive/2026-12-17-*`; sem deploy do bump/CI por ausência de CI):
  - [bridge-session-lifecycle](../../openspec/changes/archive/2026-12-17-bridge-session-lifecycle/tasks.md) — AUR-103: timeout de 15 s e cancelamento assíncrono de `get-session-stats`, lock de criação PI e stats sem cache; cancelamento de stats não diretamente provado live.
  - [bridge-cancel-and-telegram-feedback](../../openspec/changes/archive/2026-12-17-bridge-cancel-and-telegram-feedback/tasks.md) — follow-up de AUR-103: coalescência de cancelamentos, aborto correlacionado distinto de falha PI, terminal/cleanup únicos e reações de confirmação opcionais e redigidas no Telegram.
- Ciclo 5.1–9 — concluído e arquivado entre 20/12/2026 e 22/12/2026, contido em v0.70.9 (implementações em v0.70.2, v0.70.5, v0.70.8 e v0.70.9 conforme `CHANGELOG.md`):
  - [ci-workflow-optimization](../../openspec/changes/archive/2026-12-20-ci-workflow-optimization/tasks.md) — linha 5.1: consolidação do CI em `ci.yml` + `gitleaks.yml` (staging `ci-next.yml` em v0.70.2), seleção conservadora por impacto, `ci-required` fail-closed e scan sempre ativo; superfície final com apenas os dois workflows.
  - [continuity-read-efficiency](../../openspec/changes/archive/2026-12-20-continuity-read-efficiency/tasks.md) — linha 6 (AUR-108): instrumentação do scan pré-turno com métricas agregadas privacy-safe (v0.70.5).
  - [rune-state-decomposition](../../openspec/changes/archive/2026-12-21-rune-state-decomposition/tasks.md) — linha 7: decomposição do `apply_bridge` em estado/sessões/fila/eventos (v0.70.8).
  - [bridge-responsibility-split](../../openspec/changes/archive/2026-12-22-bridge-responsibility-split/tasks.md) e [telegram-command-boundaries](../../openspec/changes/archive/2026-12-22-telegram-command-boundaries/tasks.md) — linhas 8–9: separação de `handleQuery` e de `commands.go` por domínio (v0.70.9).
  - [desktop-rune-distribution-gate](../../openspec/changes/archive/2026-12-22-desktop-rune-distribution-gate/tasks.md) — revisão final do CI: macOS só em eventos de distribuição e aposentadoria do gatilho `release.published` (PR #125, mergeada pós-v0.70.9; superfície verificada na v0.71.0).
- v0.72.0 — agendamento de cron por tópico com card de Ativar (dono confirma) e criação pelo agente via CLI sob política de caminho; hard rules de ferramenta enforced, soft rules em observação (stage 1). Release via PR #137 (`ea20b78`); CHANGELOG 0.72.0.
  - [cron-in-topic-activation](../../openspec/changes/archive/2026-12-27-cron-in-topic-activation/tasks.md) — activation cards, Ativar com digest, roteamento para tópico ou chat privado do dono; specs sincronizadas e change arquivada em 27/12/2026.
  - [tool-policy-enforcement](../../openspec/changes/tool-policy-enforcement/tasks.md) — política de ferramentas no bridge; task 4.5 (stage 2) pendente de revisão da allowlist e de OK de Igor.

## Arquitetura e histórico

As seções abaixo preservam as decisões e os planos da época. As referências a sprints, à TUI e a prioridades antigas não alteram a ordem acima. A TUI continua como cliente secundário.

## Done / Validated Foundation

Estas features já foram implementadas ou têm validação registrada. Elas são base do roadmap atual.

| Feature | Spec | Status | Notes |
|---------|------|:------:|-------|
| Bridge Recovery | `.specs/features/bridge-recovery/` | Validated | Auto retry with session resume, cooldown after consecutive bridge failures |
| Command Layer | `.specs/features/command-layer/` | Done | Local interception of deterministic commands; avoids unnecessary LLM calls |
| Agent Tools Fix | `.specs/features/agent-tools-fix/` | Validated | `disallowed_tools` honored end-to-end; future governance moved to guard-rails |
| PI Resilience | `.specs/features/pi-resilience/` | Validated | Retry, fallback, circuit breaker, translated actionable errors |
| Dependency Checker | `.specs/features/dependency-checker/` | Validated | Pre-flight checks for Node/npm/git/gh |
| UX Polish | `.specs/features/ux-polish/` | Mostly validated | Ack, queue/status/progress polish, better errors and help |
| **Security Guard-Rails** | `.specs/features/security-guard-rails/` | **✅ 100%** | CapabilityProfile, policy engine, bridge hooks, audit, 44 tests. Profiles: observe→privileged. Fail-closed. |
| **Persistent Project Binding** | `.specs/features/project-binding/` | Histórico | SQLite store, `/cwd` persistente via restart, fallback tópico→grupo, pipeline resolve. A integração de sessão e runtime está descrita no §1. |
| **TUI** | `docs/aurelia-tui-roadmap.md` | **✅ Sprint J** | `aurelia-tui`, IPC peer auth, multi-sessão, vision, attachments, Charm v2, tool activity (`v0.35.0`). |

---

## Responsabilidades do produto

O conceito central está fechado assim:

- **PI SDK owns**: modelo, sessão/compaction, execução de tools, context files do projeto, MCP tools e capacidades agentic nativas.
- **PI + ai-memory MCP owns**: memória Wiki transversal usada diretamente por PI/PI Code/opencode.
- **Aurelia owns**: experiência Telegram/TUI, identidade, memória operacional/produto, cron, multi-projeto, user/project scoping, auditoria e continuidade.
- **Regra de arquitetura**: quando algo já existe no PI SDK, Aurelia adapta — não reimplementa execução agentica, planning mode, worker orchestration ou `aurelia-plan` (removidos em v0.38.0).

Formulação-alvo (evolução multi-SDK — ver `.specs/features/multi-sdk/spec.md`):

```text
Telegram / TUI / Cron
        ↓
Aurelia Product Layer (SDK-agnóstico)
persona · memória operacional · ProjectWorkState · guard-rails · scheduling · prompt profiles
        ↓
engine.Engine  ← costura (Phase B); HarnessRegistry (Phase C)
        ↓
PI SDK hoje · outros harnesses depois
        ↓
Tools / FS / Web / APIs / Projetos
        ↓
Repo (AGENTS.md/CLAUDE.md) + ai-memory MCP (wiki cross-harness)
```

**Três camadas de contexto** (não confundir):

| Camada | Dono | Exemplo |
|---|---|---|
| Produto | Aurelia | persona, `ProjectWorkState`, `cwd_overlay` |
| Sessão | harness activo | `session_file`, histórico PI |
| Projeto durável | repo + ai-memory | decisões wiki, handoffs opt-in |

O objetivo é evitar dois extremos: o Aurelia não deve virar apenas um wrapper fino do PI, nem deve reconstruir o runtime agentic que o PI já entrega. A memória Wiki transversal fica no PI via `ai-memory` MCP; Aurelia mantém contexto operacional (incluindo continuidade cross-surface Telegram↔TUI quando `/cwd` activo).

**Fundação P0–P2 (fechada em v0.38.0):** PI delegation, user isolation, observability, context-scoped memory, memory boundary realignment, session/profile operability, learning nudge, TUI Sprint J, e remoção total de planning mode + orchestrator Aurelia-side.

**Histórico:** Prompt Profiles Phase 2 foi entregue em v0.39.0. A etapa seguinte da época, Project Work State, foi implementada e depois removida.

**Descartados permanentemente (não reabrir):** Plan Mode formal, `aurelia-plan` interception, Aurelia orchestrator, Agent Comms, Auto-Skills — PI SDK owns agentic execution.

> **Nota histórica:** Observability (Sprint B) foi priorizado antes de ampliar execução autônoma porque cada run precisa ser depurável por `run_id`. A execução autônoma Aurelia-side (Sprint C) foi entregue em v0.16.0 e **removida** em v0.38.0 por duplicar o PI SDK.

### Future Quality Gates

CI hardening começou pelos linters high-signal (`errcheck`, `govet`,
`ineffassign`, `staticcheck`, `unused`) com baseline limpo. Reavaliar em sprint
futuro os gates que ficaram fora por ruído de estilo/PT-BR ou constantes
artificiais: `gocritic`, `misspell`, `goconst`, além dos checks de estilo do
`staticcheck` `ST1020`, `ST1016` e `ST1005`.

---

## 0. Delegate to PI SDK Native ✅

**Spec:** `.specs/features/delegate-to-pi-sdk/`
**Tasks:** `.specs/features/delegate-to-pi-sdk/tasks.md`
**Status:** ✅ Concluído em v0.13.7 (2026-05-22)
**Prioridade:** P0 - Fechado

**O que foi entregue:**
- Bridge: `ModelRegistry.find()` + fallback por ID exato.
- Bridge: `SettingsManager.compaction.enabled=true`.
- Bridge: `DefaultResourceLoader(noContextFiles=false)` - PI SDK carrega `CLAUDE.md`/`AGENTS.md`.
- Bridge: Security hooks via `session.agent.beforeToolCall`.
- Go: session store simplificada (session_file em vez de sessionID).
- Go: auto-reset por token threshold removido; PI compaction é fonte de verdade.
- Go: evaluator de policy removido; Bridge é fonte de verdade para enforcement.
- Go: prompt builder delegou loading de context files ao PI SDK.

**Decisões:**
- `internal/agents/` mantido como produto Aurelia. Sem migração para PI SDK.
- `internal/persona/`, `internal/dream/`, `internal/cron/` mantidos.

**Fixes adicionais no fechamento (v0.13.7):**
- Modelo não encontrado → erro claro (não mais log silencioso)
- Auth symlink (credenciais sempre em sync)
- `/stop` com userID
- Config: `omitempty` não perde mais campos sensíveis
- Goroutine `chatActionLoop` com `defer recover()`
- Branch policy: feature/stable/main workflow

**Princípio:** preservar persona, memory, cron, Telegram UX e project binding no Aurelia; delegar engine/session/context/tools/execução agentica ao PI SDK.

---

## 1. User Isolation

**Spec:** `.specs/features/multi-user-profiles/`
**Design:** `.specs/features/multi-user-profiles/design.md`
**Tasks:** `.specs/features/multi-user-profiles/tasks.md`
**Status:** ✅ MVP + runtime hardening auditados em 2026-05-22
**Prioridade:** P0 foundation - fechado para sessão/runtime

**Problem fechado:** A whitelist permite múltiplos `user_id`s. O runtime agora separa sessão PI, cancelamento, status, reset, active commands do Bridge, persona/user memory base, nudge buffer e cron owner por usuário.

**Entregue:**

- `TurnContext` e `SessionKey{chat_id, thread_id, user_id}`;
- `ConversationKey{chat_id, thread_id}` para `/cwd` e project binding compartilhado por conversa/tópico;
- `internal/users/` - Profile, Resolver, Store, Onboarder e SQLite onboarding state;
- `UserGate` antes de comandos/pipeline;
- USER/persona/memória pessoal por usuário;
- cron owner normalizado e lifecycle methods owner-scoped;
- comando CLI `migrate-multi-user` com lock/marker, `--resume` e `--force`;
- `/users`, `/forgetme`, owner-only guards;
- runtime sem chamadas legacy de sessão PI (`sessions.Get/Set/ClearSession/Deactivate/GetWithState`) fora de compat/testes;
- `Cancel`, `WorkStatus`, `CancelAllForUser`, Bridge `get-state/abort/steer/follow-up` e `chatKey` com `user_id`;
- regressões para dois usuários no mesmo chat/thread não compartilharem `session_file`/active run/reset.

**Fora deste sprint:**

- ✅ Memória escopada por contexto conversacional implementada em Sprint E (`Context-Scoped Memory`, v0.20.0). `runtime.TopicMemoryDir` e `TopicCwdOverlayDir` estão em produção.
- O `continuity.Store` permanece `ConversationKey{chat_id, thread_id}` por semântica atual de conversa/tópico. Os patches usam o `session_file` user-scoped correto; continuidade privada por usuário fica como decisão futura antes de Nudge profundo, se necessário.

**Por que era P0:** sem `user_id` propagado integralmente, Auto-Skills, memória e nudge poderiam vazar estado entre usuários autorizados. O caminho crítico de sessão/runtime está fechado.

---

## 2. Operational Observability

**Spec:** `.specs/features/operational-observability/`
**Design:** `.specs/features/operational-observability/design.md`
**Tasks:** `.specs/features/operational-observability/tasks.md`
**Status:** ✅ Implementado em v0.14.0 (2026-05-23)
**Prioridade:** P0 - Fechado

**Problem:** Aurelia já tem `runlog`, `/status`, progresso Telegram, audit log e cron executions, mas a observabilidade é fragmentada. Para depurar produção, ainda é preciso correlacionar manualmente Telegram input, `request_id`, Bridge events, session_file, runlog, audit.log e logs do daemon.

**Scope:**

- `run_id` propagado de Telegram/cron até Bridge/runlog/audit;
- logs estruturados com campos estáveis (`run_id`, `request_id`, `chat_id`, `thread_id`, `user_id`, `phase`);
- expansão de `run_journal` com provider/model/agent/profile/duração/tokens/custo/fallback/timeout/error_class;
- tabela `run_events` com timeline fase-a-fase;
- `/debug` e `aurelia debug` para latest run, run específico, erros recentes e métricas;
- métricas locais por SQLite: sucesso/falha, latência, tokens, custo, fallback, provider/model e cron.

**Por que era P0:** runs longos no PI SDK exigem correlacionar Telegram input, bridge events, runlog e timeline — sem isso, debugging de produção é manual.

---

## 3. Close Orchestration Cycle (Removed)

**Spec:** `.specs/features/agent-orchestration-execution/` (superseded)
**Status:** 🗑️ Removido em v0.38.0 (2026-06-30)

**Decision:** Aurelia-side orchestration (`internal/orchestrator/`, `aurelia-plan` interception, `/execute`) was removed entirely. Agentic execution — planning, tools, multi-step work, human approvals — belongs to the **PI SDK**. The pipeline is message → bridge → reply.

**Historical note:** v0.16.0 shipped a closed orchestration cycle, but the architecture duplicated PI SDK capabilities and assumed Aurelia-specific project layouts. Do not reintroduce.

---

## 4. Plan Mode (Removed)

**Decision (2026-05-24):** Aurelia no longer has a formal Plan Mode. Planning remains conversational and user-driven, case by case.

**What was removed:**
- `internal/planning/` package (types, SQLite store, observer, prompt, discover)
- `/plan*` and `/execute` commands, menu entries, help text
- Plan Mode prompt injection, offer heuristic, planning intent detection
- Artifact observation and reconciliation in the pipeline

**Also removed in v0.38.0 (2026-06-30):**
- Legacy `aurelia-plan` interception, pending plans, `/execute`, and `internal/orchestrator/`
- Agentic execution is owned by the PI SDK; Aurelia delivers bridge results as-is

---

## 5. Context-Scoped Memory

**Spec:** `.specs/features/project-memory/`
**Status:** ✅ Concluído em v0.20.0 (2026-05-28)
**Depende de:** User Isolation (para paths `users/<id>/`)

> **Decisão de design (2026-05-30):** O modelo original `(user_id, project_slug)` foi substituido por `(user_id, context_key)`. O `project_slug` como eixo central da memória impunha uma estrutura de "projeto" que o Aurelia deliberadamente não quer impor - pela mesma razão que o Plan Mode foi removido. A memória deve emergir do contexto conversacional, não de uma entidade formal.

**Problem:** a memória atual é global por `cwd` com detecção automática via `scanForProject`. Com User Isolation, precisa ser escopada por utilizador - mas o eixo correto é o **topic/thread** como escopamento primário natural, com `/cwd` como overlay declarativo e opt-in quando o utilizador quer ancorar a sessão a um diretório de trabalho.

**Modelo de camadas:**

```text
Prompt assembly por TurnContext:
  1. Aurelia persona (IDENTITY + SOUL)     - sempre
  2. User global                           - sempre
  3. Topic memory                          - sempre
  4. CWD overlay (se /cwd declarado)       - opt-in, por tópico
  5. Project team (se /cwd declarado)      - opt-in, compartilhado
```

**Scope:**

- `runtime.PathResolver` com métodos `UserMemoryDir`, `TopicMemoryDir`, `TopicCwdOverlayDir`;
- **remover `scanForProject`** e qualquer travessia automática do filesystem;
- `/cwd` como overlay declarativo persistido por `ConversationKey{chat_id, thread_id}`;
- topic memory em `~/.aurelia/topics/chat_<id>/thread_<id>/` (✅ canonical desde D0);
- cwd overlay em `~/.aurelia/topics/chat_<id>/thread_<id>/cwd_overlay/`;
- project team memory em `~/.aurelia/projects/<slug>/team/` (✅ canonical desde D0) - opcional, só quando `/cwd` ativo;
- prompt assembly com camadas corretas por `TurnContext`;
- dream/nudge com targets escopados por camada.

**Por que antes do nudge:** estas camadas continuam sendo o contrato operacional de contexto do Aurelia; precisam estar corretas antes de qualquer aprendizado em background.

---

## 6. Memory Boundary Realignment

**Spec:** `.specs/features/wiki-memory/`
**Status:** ✅ Concluído como decisão documental em 2026-06-02; Wiki Gateway interno descartado
**Depende de:** User Isolation + Context-Scoped Memory

**Problem:** o plano anterior criava um Wiki MCP interno no Aurelia. Isso duplicaria o `ai-memory` MCP já usado diretamente pelo PI e violaria a regra de não competir com capacidades do PI/MCP.

**Scope:**

- descartar servidor MCP Wiki interno no Aurelia;
- registrar `ai-memory` MCP como camada Wiki transversal no PI;
- separar memória operacional/produto do Aurelia de memória Wiki transversal;
- revisar `project-memory`, `learning-nudge`, `PROJECT.md`, `README.md` e responsibility model;
- não especificar chamadas PI/`ai-memory` não verificadas.

**Princípio:** PI + `ai-memory` MCP owns Wiki memory; Aurelia owns product context and guard-rails.

---

## 7. Session/Profile Operability

**Spec:** `.specs/features/session-profile-operability/`
**Status:** ✅ Concluído em v0.21.0 (2026-06-02)
**Depende de:** User Isolation + Operational Observability/runlog + Project Binding + Security Guard-Rails

**Problem:** antes de aprofundar memória/nudge, Aurelia precisa fechar lacunas operacionais básicas: correlação durável entre Pi session e mensagens Telegram, perfis de modo por usuário, timezone de cron e fallback de cwd para chats privados.

**Scope:**

- Runlog Message Bridge: `inbound_message_id`, `outbound_message_id`, `GetLastOutboundMessage` e nudge threading;
- Mode Profiles: `Profile.ActiveMode`, overlays `mode_<name>.md`, comando `/mode`, listagem ativa e checkpoint tag;
- Profile enrichment: `Profile.Timezone`, `Profile.DefaultCWD`, cron timezone-aware e onboarding de timezone;
- features independentes, sem reimplementar histórico de conversa do PI.

**Prioridade histórica:** P0/P1 - antecedeu Learning Nudge confiável e melhora operação diária de cron/private chats.

---

## 8. Learning Nudge - Scoped Memory Review

**Spec:** `.specs/features/learning-nudge/`
**Status:** ✅ Implementado (v0.9.0–v0.21.1, evolução contínua)
**Depende de:** User Isolation + Context-Scoped Memory + Security Guard-Rails + Memory Boundary Realignment + Session/Profile Operability

**Problem:** extração por-turn/snippet perde contexto; nudge profundo precisa ser escopado para não vazar entre usuários/contextos e não deve depender de uma Wiki interna do Aurelia.

**Scope:**

- transcript recorder por `SessionKey`;
- redaction antes de chamar PI;
- `CapabilityProfile=edit_project`, sem `Bash`;
- sugestões/updates escopados para memória operacional; escrita em Wiki transversal só via PI/`ai-memory` quando houver caminho explicitamente configurado e verificado;
- sugestões de Auto-Skills, sem criar skills automaticamente.

---

## 8b. Prompt Profiles — `/mode`, `/agents`, `@profile`

**Spec:** `.specs/features/prompt-profiles/`
**Status:** 🟡 Parcial — Phase 0–2 ✅ (`internal/profiles`, user-private, TUI/Telegram parity); **Phase 3 = multi-SDK Phase C**
**Depende de:** Session/Profile Operability + Security Guard-Rails + **Bridge Adapter Interface (Phase B)**
**Complementa:** Project Work State (Phase A) — continuidade cross-surface independente do harness

**Problem:** `/mode`, `/agents` e `@agent` estavam conceitualmente próximos demais: todos eram prompt injections/context hints enviados ao SDK, mas a documentação tratava parte deles como “agentes” executores. Isso conflita com a boundary canônica: SDKs executam; Aurelia injeta personalidade, contexto e policy.

**Scope:**

- unificar o conceito como **Prompt Profiles**;
- `/mode <profile>` define o profile padrão;
- `@profile <pedido>` aplica override one-shot;
- `/agents` permanece por compatibilidade, mas vira catálogo de profiles;
- regra de precedência: `@profile` explícito > `/mode` ativo > `general`;
- evitar composição concorrente de overlays fortes por padrão;
- esconder metadata operacional no catálogo público/grupo.

**Princípio:** Aurelia é a camada de personalidade/contexto acima dos harnesses. Profiles empacotam o pedido; SDKs executam.

**Phase 3 (pendente):** `profile.Harness` → `engine.Registry.Resolve()`; fail-closed se harness desconhecido; `run_journal.harness`; sessão keyed por `(chat, thread, user, harness)`. Ver `.specs/features/prompt-profiles/spec.md` §13 e `multi-sdk/design.md`.

---

## 8c. Multi-SDK — Plano unificado

**Spec:** `.specs/features/multi-sdk/`
**Status:** 📋 Draft — 2026-06-30; **histórico/deferido (2026-11-27)** — reavaliar após a continuidade entre interfaces (§13). Phase A foi implementada e removida; não reimplementar.
**Depende de:** Delegate to PI SDK ✅, Prompt Profiles Phase 0–2 ✅, TUI ✅, Project-Scoped Memory ✅

**Problem:** specs fragmentadas (`bridge-adapter-interface`, `prompt-profiles` Phase 3) sem tese de produto unificada; continuidade Telegram↔TUI incompleta apesar de `cwd_overlay` unificado; `entrypoint` vs `harness` não distinguidos.

**Fases:**

| Fase | Feature | Branch sugerida |
|---|---|---|
| A | Project Work State | `feature/project-work-state` |
| B | Bridge Adapter Interface | `refactor/bridge-adapter-interface` |
| C | Harness routing | `feature/multi-harness-routing` |
| D | Segundo harness | TBD |

**Invariante:** `buildSystemPrompt` (persona, memória, `ProjectWorkState`) monta **antes** de qualquer adapter — ver `bridge-adapter-interface/spec.md` §Product Layer Invariants.

**Estimativa até multi-SDK ready (sem 2º motor):** ~7 dias.

---

## 9. Agent Comms (Discarded)

**Spec:** `.specs/features/agent-comms/`
**Status:** 🗑️ Descartado - 2026-06-02
**Decision:** Agent-to-agent communication between workers is the PI SDK's
responsibility, not Aurelia's. Aurelia manages Telegram messages, identity,
operational memory, and guard-rails. Worker orchestration (task decomposition,
subtask execution, inter-worker messaging) belongs to the PI SDK runtime.
Keeping Agent Comms in Aurelia would duplicate PI SDK capabilities and violate
the architectural boundary established in Sprint 0 (Delegate to PI SDK).

---

## 10. Auto-Skills (Discarded)

**Spec:** `.specs/features/auto-skills/`  
**Status:** 🗑️ Descartado — 2026-06-02  
**Decision:** Skill creation, loading, and execution are PI SDK responsibilities.
Aurelia's job is to know WHO is talking (identity/persona), in WHAT mode
(developer/research/general), and with WHAT context (memory layers + /cwd).
The execution engine (tools, skills, task decomposition) belongs to the PI SDK
runtime. Duplicating skill management in Aurelia would violate the architectural
boundary established in Sprint 0 (Delegate to PI SDK).

---

## 11. TUI — Transport Abstraction (Fase 0)

**Spec:** `.specs/features/tui-transport-abstraction/`
**Status:** ✅ Validated
**Implementado em:** `feature/tui-transport-abstraction`
**Depende de:** Session/Profile Operability (Sprint G, ✅)

**Problem:** o `pipeline.Output` e sua única implementação (`telegramPipelineOutput`) misturavam comportamento genérico de envio de mensagens com comportamento específico do Telegram (reações com emoji, deleção de mensagens, progresso baseado em edição, execução de planos via `BotController`). Construir a TUI diretamente sobre esse código forçaria no-ops forçados ou vazamento de tipos `telebot`.

**Scope:**

- tornar `pipeline.Output` transport-agnóstico;
- estender `transport.Transport` com `MessageHandle` e capacidades opcionais (`DeletableTransport`, `ReactableTransport`);
- criar `transportOutput` — implementação genérica de `Output` sobre qualquer `transport.Transport`;
- refatorar `telegramPipelineOutput` para thin adapter sobre `TelegramTransport`;
- atualizar todos os fakes de teste de `Output` e `Transport`;
- zero regressão no Telegram.

**Decisão:** `MessageHandle` opaco (`any`); capabilities via type assertion; `transportOutput` genérico em `internal/pipeline/transport_output.go`.

---

## 5.5. Project-Scoped CWD Overlay ✅

**Spec:** `.specs/features/project-scoped-memory/`
**Status:** ✅ Validated (v0.37.0 code, v0.38.1 closure)

**Problem:** `cwd_overlay` fragmentado por `(chatID, threadID)` — TUI e Telegram não partilhavam factos de projeto com o mesmo `/cwd`.

**Entregue:**

- `cwd_overlay` em `~/.aurelia/projects/<slug>/cwd_overlay/` (independente de chat/thread);
- migração `migrate-cwd-overlay`;
- `topic` memory permanece por conversa; `user_global` inalterado.

**Gap histórico (Sprint L):** a continuidade de *trabalho activo* (goal, intent, checkpoint) ficou por `chatID` no ProjectWorkState. A Phase A foi implementada em Julho/2026 e removida na consolidação de memória de 2026-11-08; não é gap pendente nem trabalho a reimplementar.

---

## 13. Decisões de sequência

A [tabela de prioridades](#prioridades-e-critérios-de-conclusão) substitui a ordem de novembro e a ordem das fases anteriores. A sequência vigente é 1–9, com a prioridade [ci-workflow-optimization](../../openspec/changes/archive/2026-12-20-ci-workflow-optimization/tasks.md) (linha 5.1; base `b7f8426`) imediatamente antes da linha 6, sem renumerar nem reordenar 6–9 (linhas 1–3 entregues em v0.70.0; linha 4 concluída e arquivada em 17/12/2026, sem release; linha 5 (AUR-103) e follow-up arquivados em 17/12/2026 na base v0.70.1, mantendo a ressalva de cancelamento de stats não diretamente provado live; linhas 5.1 e 6–9 concluídas e arquivadas entre 20/12/2026 e 22/12/2026, contidas em v0.70.9, com a revisão final de gatilhos do CI (PR #125) mergeada pós-release e sua superfície verificada na v0.71.0); as extrações 7–9 preservam os contratos da base após continuity-correctness (AUR-106/107). Multi-SDK permanece condicionado à necessidade demonstrada de outro motor; o desenho histórico está em `.specs/features/multi-sdk/`.

**Superseded specs (do not implement):** `agent-orchestration-execution/`, `plan-mode-architecture/`, `auto-skills/`, `agent-comms/`, `wiki-memory/` (gateway interno).

**Rejeitado como dependência:** dotcontext PREVC/orchestrator — inspiração pontual apenas (sensores, replay).

---

## 12. TUI (Terminal User Interface)

**Spec:** `docs/aurelia-tui-roadmap.md` + `.specs/features/tui-transport-abstraction/`
**Status:** ✅ Sprint J completo — Fases 0–5 mergeadas em `main` (`v0.35.0`)
**Depende de:** TUI — Transport Abstraction (Fase 0, ✅) + Context-Scoped Memory (Sprint E, ✅) + Memory Boundary Realignment (Sprint F, ✅) + Session/Profile Operability (Sprint G, ✅)

**Problem:** o Telegram é hoje o único ponto de entrada conversacional da Aurelia. Isso cria fricção no contexto de terminal, sessões não retomáveis cross-surface e dependência de conectividade externa.

**Scope:**

- IPC layer via Unix socket para comunicação com daemon (Fase 1);
- TUI MVP com Bubble Tea: sidebar, viewport, input, streaming (Fase 2);
- multi-sessão local com namespace reservado (Fase 3);
- painel de estado do projeto (cwd, memória, checkpoints) (Fase 4);
- image input, document attachments, polish Charm v2, `--session`, tool activity (Fases 4.5–5);
- IPC peer UID auth (`SO_PEERCRED` / `LOCAL_PEERCRED`) (Fase 1, concluída).

**Decisão:** Unix socket + JSON lines no MVP; gRPC em P2. Bubble Tea/Lipgloss/Bubbles/Glamour v1 no MVP para reduzir risco de migração de module paths; migração Charm v2 fica para polish/distribuição. Binary separado `aurelia-tui`.

---

**Fundação histórica (completa):**

```text
0. Delegate to PI SDK ✅ → 1. User Isolation ✅ → 2. Observability ✅
→ ~~3. Orchestration~~ 🗑️ → D0 Memory hygiene ✅ → 5. Context Memory ✅
→ 6. Memory Boundary ✅ → 7. Session/Profile ✅ → 8b. Prompt Profiles 🟡
→ 8. Nudge ✅ → 11. Transport Abstraction ✅ → 12. TUI ✅
```

## Mapa de implementação por sprint

> **Mapa histórico (Jun/2026):** preserva o plano da altura. As marcações de
> Phase A como “próxima/pendente” foram superseded: ProjectWorkState foi
> implementado e removido em 2026-11-08. Phases B–D estão deferidas até a
> reavaliação após as workstreams de `REVIEW_2026_11.md` (ver §13).

```
Sprint 0: Delegate to PI SDK Native
  ├─ ✅ Bridge: simplify model resolution
  ├─ ✅ Bridge: PI compaction + PI context-file loading
  ├─ ✅ Go: remove policy evaluator duplication; keep config/profile types
  ├─ ✅ Go: simplify session store around PI session_file
  ├─ ✅ Go: remove auto-reset/token-threshold lifecycle
  ├─ 🟡 Go: prompt builder reduced, but still owns Aurelia persona/memory/Telegram sections
  ├─ 🟡 Decision superseded by Prompt Profiles: keep legacy `internal/agents` as compatibility loader for Aurelia Prompt Profiles; investigate SDK-native mappings via adapters later
  └─ 🟡 Validation/docs: E2E specialist + stale specs cleanup

Sprint A: User Isolation MVP + runtime hardening
  ├─ ✅ TurnContext + SessionKey/ConversationKey
  ├─ ✅ internal/users/ (Profile, Resolver, Store, Onboarder)
  ├─ ✅ CLI migrate-multi-user
  ├─ ✅ cron owner normalizado
  ├─ ✅ session isolation + persona per-user
  ├─ ✅ memory/dream per-user base
  ├─ ✅ pipeline integration + UserGate
  ├─ ✅ owner-only commands
  ├─ ✅ CancelAllForUser + active run/cancel/status/get-state user-scoped
  └─ ➡️ Context-scoped memory (topic + cwd overlay) movida para Sprint E

Sprint B: Operational Observability (T0-T12 do tasks.md) ✅ v0.14.0
  ├─ ✅ RunContext + field map
  ├─ ✅ slog estruturado configurável
  ├─ ✅ run_journal expandido
  ├─ ✅ run_events timeline
  ├─ ✅ pipeline/Bridge retry/fallback/timeout events
  ├─ ✅ /status com run_id curto
  ├─ ✅ aurelia debug CLI
  ├─ ✅ /debug owner-only
  └─ ✅ métricas locais por SQLite

Sprint C: ~~Close Orchestration Cycle~~ 🗑️ Removed v0.38.0
  Entregue em v0.16.0, removido por duplicar PI SDK (ver §3).
  Não reintroduzir `internal/orchestrator/` nem `aurelia-plan`.

Sprint D0: Memory Contract & Spec Hygiene ✅ v0.16.1
  ├─ AGENT_RESPONSIBILITY_MODEL.md - canonical PI↔Aurelia boundary
  ├─ project-memory spec: topic path `~/.aurelia/topics/`, team path `~/.aurelia/projects/<slug>/team/`
  ├─ wiki-memory spec: layers aligned with project-memory (superseded later by PI + ai-memory MCP)
  ├─ ARCHITECTURE.md: remove stale orchestration statements (cycle wired since v0.16.0)
  ├─ STACK.md: Go 1.26.3, Node >=20.6.0
  ├─ memoryux/ + pipeline/ topic dirs canonicalized to `~/.aurelia/topics/`
  ├─ runtime: ProjectTeamMemoryDir → `~/.aurelia/projects/<slug>/team/`
  └─ README: memory layers updated, Node.js >=20.6.0

Sprint D: ~~Plan Mode (T-1-T13 do tasks.md)~~  🗑️ Removido 2026-05-24
  Planejamento permanece conversacional, sem Plan Mode explícito.
  internal/planning/ removido. /plan* removidos.
  Orquestrador e aurelia-plan removidos em v0.38.0 — PI SDK executa.

Sprint E: Context-Scoped Memory ✅ v0.20.0
  ├─ ✅ runtime.PathResolver: UserMemoryDir, TopicMemoryDir, TopicCwdOverlayDir
  ├─ ✅ remover scanForProject e travessia automática do filesystem
  ├─ ✅ /cwd como overlay declarativo por ConversationKey (sem auto-detecção)
  ├─ ✅ cwd_overlay em ~/.aurelia/topics/<chat>/<thread>/cwd_overlay/
  ├─ ✅ prompt assembly: user_global + topic + cwd_overlay + team
  └─ ✅ dream/nudge com targets escopados por camada

Sprint F: Memory Boundary Realignment ✅ docs/decision
  ├─ ✅ descartar MCP Wiki interno
  ├─ ✅ registrar PI + ai-memory MCP como Wiki transversal
  ├─ ✅ separar memória operacional do Aurelia de Wiki memory do PI
  └─ ✅ ajustar specs dependentes principais

Sprint G: Session/Profile Operability ✅
  ├─ Runlog Message Bridge: completar nudge threading/fallback se ainda pendente
  ├─ Profile fields: ActiveMode, Timezone, DefaultCWD
  ├─ /mode + mode overlays no prompt
  ├─ cron timezone-aware
  ├─ DefaultCWD fallback só em private chat
  └─ onboarding timezone

Sprint G2: Prompt Profiles 🟡 (Phase 0–2 ✅)
  ├─ ✅ `/mode` = default Prompt Profile
  ├─ ✅ `@profile` = one-shot Prompt Profile override
  ├─ ✅ `/agents` = compatible Prompt Profile catalog
  ├─ ✅ `internal/profiles` + user-private profiles (Phase 2)
  ├─ ✅ TUI `/mode` + `/agents` parity
  └─ ⏳ Phase 3 harness routing → Sprint N

Sprint H: Learning Nudge ✅ (v0.9.0–v0.21.1)
  ├─ ✅ transcript recorder por SessionKey
  ├─ ✅ redaction + profile edit_project
  └─ ✅ sugestões/updates escopados; Wiki transversal só via PI + ai-memory quando configurado

Sprint K: TUI ✅ (v0.27.1–v0.35.0)
  ├─ ✅ Fase 0: Transport Abstraction
  ├─ ✅ Fase 1: IPC Layer + peer UID auth
  ├─ ✅ Fase 2: TUI MVP
  ├─ ✅ Fase 3: Multi-sessão local
  ├─ ✅ Fase 4: Painel de Estado do Projeto
  ├─ ✅ Fases 4.5–4.6: Image input + document attachments
  └─ ✅ Fase 5: Polish Charm v2, distribuição, tool activity

Sprint K2: Project-Scoped Memory ✅ (v0.37.0–v0.38.1)
  ├─ ✅ cwd_overlay por projectSlug (TUI + Telegram + grupos)
  ├─ ✅ migrate-cwd-overlay
  └─ ⏳ gap: continuidade activa ainda por chatID → Sprint L

Sprint L: Project Work State — Multi-SDK Phase A 📋
  ├─ ⏳ ProjectWorkState (userID + projectSlug) em continuity.db
  ├─ ⏳ dual-write turn lifecycle quando /cwd activo
  ├─ ⏳ prompt: Project Work State vs Conversation Continuity
  ├─ ⏳ buildSurfaceInstructions (TUI sem bloco Telegram)
  ├─ ⏳ entrypoint: tui no runlog
  └─ ⏳ live: Telegram → TUI "onde paramos?"

Sprint M: Bridge Adapter Interface — Multi-SDK Phase B 📋
  ├─ ⏳ internal/engine/ (Engine, Request, Event, MockEngine)
  ├─ ⏳ bridge/adapter.go (PIAdapter)
  ├─ ⏳ pipeline sem bridge.Request em produção
  └─ ⏳ ARCHITECTURE.md + product layer invariants

Sprint N: Multi-Harness Routing — Multi-SDK Phase C 📋
  ├─ ⏳ engine.Registry + wire app.go
  ├─ ⏳ profile.Harness → Resolve (fail-closed)
  ├─ ⏳ SessionKey + harness; migração sessões → pi
  ├─ ⏳ run_journal.harness + debug CLI
  └─ ⏳ ProjectWorkState invariável ao trocar harness

Sprint O: Segundo Harness — Multi-SDK Phase D ⏳
  └─ ⏳ motor TBD; spec dedicada quando Igor escolher
```

## Nota de implementação incremental

A base incremental de `User Isolation` já foi entregue e auditada:

```text
TurnContext
SessionKey com user_id
ConversationKey para /cwd e project binding
internal/users/
UserGate
cron owner
migração CLI
active run / Bridge commands user-scoped
```

A remediação de novembro está registrada nas entregas de referência. O ciclo anterior foi encerrado em v0.69.0; em v0.70.0 foram entregues as linhas 1–3 (AUR-101, AUR-102 e AUR-104–107). A linha 4 (AUR-005) foi concluída em 17/12/2026 (8/8 tarefas, change arquivada sem release). A linha 5 (bridge-session-lifecycle, AUR-103) e o follow-up `bridge-cancel-and-telegram-feedback` foram concluídos e arquivados em 17/12/2026 na base v0.70.1 (`9cbdfcb`), sem deploy do bump/CI (CI ausente); permanece a ressalva de que o cancelamento de stats não foi diretamente provado live. A linha 5.1 (`ci-workflow-optimization`) e as linhas 6–9 foram concluídas e arquivadas entre 20/12/2026 e 22/12/2026, contidas em v0.70.9; a revisão final de gatilhos do CI (`desktop-rune-distribution-gate`, PR #125) entrou pós-release e sua superfície foi verificada na v0.71.0. Não reabrir changes arquivadas.

## Fase 4 — Backlog (sem implementação agendada)

- **Long-flow UX v2:** evolução de UX de sessões longas após as medições do ciclo atual.
- **Favoritos/histórico de `/cwd`:** seleção de projetos recorrentes.
- **Multi-SDK:** somente com necessidade demonstrada de outro motor (Fase D; Fases B–D adiadas).

## Backlog histórico não agendado

- **ai-memory UX:** reforço handoff/long-flow; comando `/handoff` opcional (sem gateway Go)
- **Sensores/evidência** inspirados em dotcontext (cron, validação pós-turno) — não PREVC
- Human approval flow para guard-rails ambíguos
- OS sandbox para Bridge
- TUI: gRPC local para múltiplas surfaces (desktop app, VS Code extension)

**Backlog descartado:** Cross-device Agent Comms, Auto-Skills, Plan Mode, Aurelia orchestrator, Wiki MCP interno.

## Notas de visão

Aurelia é **personal agent persistente** via Telegram e Desktop Rune, com TUI opcional. Não é IDE, SaaS multi-tenant, nem harness universal tipo dotcontext.

- **Go / Aurelia:** produto — persona, memória operacional, continuidade cross-surface, UX, cron, guard-rails.
- **PI SDK:** motor atual. A abstração `engine.Engine` permanece proposta.
- **ai-memory MCP:** wiki e handoffs cross-harness (via tools do motor, não daemon Go).
- **Repo:** regras de execução (`AGENTS.md`, `.specs/`).

Ver `.specs/features/multi-sdk/spec.md` e `.specs/codebase/AGENT_RESPONSIBILITY_MODEL.md`.
