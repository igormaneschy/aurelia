## Context

A aprovação humana do cron (v0.56.0) garante que jobs sem grant não entram na fila e que o claim de dispatch é transacional. O runtime à volta dessa garantia ainda tem lacunas: o scheduler processa jobs em série e aborta o lote no primeiro erro de persistência; o resultado da entrega é devolvido como erro da execução; a resolução de prefixo de ID é global; e o proxy do bridge limpa o pedido pendente no cancelamento sem pedir cancelamento ao processo. Ver proposal.md para a motivação.

## Goals / Non-Goals

**Goals:**

- Isolar erros de persistência por job e continuar o lote.
- Separar estado de execução de estado de entrega, com migração aditiva.
- Escopar resolução e mutações de jobs ao owner autenticado.
- Cancelar/limpar pedidos de cron no bridge sem deixar execução órfã.
- Provar que cwd aprovado inválido falha fechado, sem degradação silenciosa.

**Non-Goals:**

- Concorrência limitada de jobs (AUR-024), prioridade/aging (AUR-026) e contrato de retry/liveness do cron (AUR-027); exigem medição/decisão e ficam para follow-ups.
- Itens operacionais/bridge AUR-033–AUR-041 (drain, shutdown, provider env, prune, config atómica, logger, ping, npm).
- Suporte a MCP ou exceção read-only no cron; pertencem ao domínio de autorização.
- Redesenho do schema de aprovação ou do ponto de linearização do dispatch.

## Decisions

1. **Agregação de erros por lote.** O scheduler continua após um erro de persistência de um job, registra o erro com o ID do job e devolve um erro agregado no fim do lote. Falhas de execução do agente continuam a ser gravadas como estado do job e não abortam o lote. Alternativa rejeitada: manter o retorno imediato, que transforma um job com problema de escrita num bloqueio de todos os jobs devidos.
   - O contador devolvido por RunDueJobs continua a contar jobs processados; o erro agregado permite ao chamador distinguir “lote parcial” de “lote falhou por completo”.
   - O próximo poll pode tentar de novo o job cuja persistência falhou; não há backoff novo nesta slice.

2. **Estado de entrega separado.** CronExecution ganha delivery_status e delivery_error (TEXT, default vazio) com migração aditiva. Valores: success, failed, skipped (sem destino, chat 0) e vazio para linhas antigas. O status da execução permanece success/failed/interrupted; o last_status e o last_error do job continuam a refletir a execução, não a entrega.
   - ExecuteJob passa a devolver o resultado da entrega no ExecutionResult e deixa de devolver um erro de entrega como erro da execução. O scheduler grava os dois resultados na mesma transação de persistência.
   - Alternativa rejeitada: codificar a entrega no status da execução, que foi a causa do falso “failed”.
   - A UI de listagem pode mostrar a entrega numa slice futura; nesta slice o registo e os logs são a fonte de verdade.

3. **Resolução de ID escopada ao owner.** O store expõe ResolveJobIDForOwner(owner, prefix), com WHERE owner_user_id = ? AND id LIKE ?. As operações de delete/pause/resume usam sempre essa resolução; o CLI resolve o owner explícito ou o owner padrão configurado antes de agir. A resolução global deixa de existir.
   - Alternativa rejeitada: resolver globalmente e só depois comparar o owner, que ainda revela ambiguidade/existência de jobs alheios.
   - O list por chat pode continuar sem owner (leitura operacional), mas as mutações exigem owner.

4. **Cancelamento best-effort centralizado.** No proxy de Bridge.Execute, quando o ctx termina, além de limpar o pending local, o bridge tenta enviar um CancelRequest com um contexto novo e curto (timeout de 5s) para o request_id em voo. A tentativa é best-effort, não bloqueia o retorno e é idempotente. ExecuteSync devolve o erro de contexto quando o cancelamento acontece, para o scheduler gravar interrupted/failed em vez de sucesso.
   - A compensação existente no pipeline interactivo pode permanecer; um cancel duplicado é tolerado pelo bridge.
   - Alternativa rejeitada: corrigir apenas o caller de cron, deixando outros callers com o mesmo risco de órfão.

5. **Cwd inválido falha fechado por binding.** A verificação é feita pelo fingerprint do pedido: se o diretório aprovado desaparecer, o pedido efetivo muda (cwd vazio, perfil read_only, ferramentas diferentes) e o claim falha, deixando o job pendente. A slice adiciona um teste de regressão; só se o teste mostrar execução read-only silenciosa é que se adiciona uma validação explícita antes do claim.
   - Isto reutiliza a garantia de AUR-028 em vez de duplicar uma regra de autorização.

## Risks / Trade-offs

- [Migração aditiva em cron_executions] → colunas com default; o binário anterior ignora-as; rollback não perde dados.
- [Cancel duplicado no pipeline] → CancelRequest best-effort com timeout; o bridge tolera target inexistente e o pipeline mantém a compensação.
- [Erro agregado no scheduler] → o poll seguinte pode repetir o job com falha de persistência; logs incluem job_id e o erro, sem mascarar o lote.
- [CLI sem owner] → passa a falhar com mensagem acionável em vez de operar sobre jobs de outro owner; scripts devem passar --owner-user-id ou ter owner padrão.
- [UI de entrega] → nesta slice a falha de entrega não aparece no /cron list; fica registada na execução e nos logs.

## Migration Plan

1. ALTER TABLE cron_executions para adicionar delivery_status e delivery_error com default vazio; não há backfill.
2. Deploy do binário; a migração corre no arranque sobre a base existente.
3. Rollback: o binário anterior ignora as colunas novas; nenhuma coluna/índice é removido.
4. Testes live: um job aprovado com entrega normal, um job sem destino e um cancelamento durante execução.

## Open Questions

- A exposição de delivery_status na listagem /cron list e no CLI pode ser decidida após a implementação, sem alterar o contrato ou as specs desta slice.
- O valor de concorrência e o contrato de retry do cron ficam para as slices AUR-024/AUR-027, depois de medição.
