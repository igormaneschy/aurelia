## Context

O menu de cron passou a exibir o detalhe de qualquer job inativo como "pausado". Um job `once` já executado tem `Active=false` e `NextRunAt=nil`, então o detalhe mostrava "pausado" mas a ação de retomar não aparecia (ela exigia `NextRunAt != nil`). No runtime, `ResumeJobByOwnerAndID` apenas marcava `Active=true`; um job recorrente sem `next_run_at` ficava ativo e nunca era agendado.

## Goals / Non-Goals

**Goals:**

- Distinguir visualmente `once` encerrado de job pausado.
- Não oferecer retomar para `once` concluído; explicar como recriar.
- Fazer retomar recorrente funcionar mesmo sem `next_run_at`.
- Rejeitar retomar de `once` concluído com erro claro.

**Non-Goals:**

- Reexecutar automaticamente um `once` concluído (é preciso criar novo job).
- Mudar autorização, aprovação, schema ou o scheduler.
- Adicionar um botão de duplicar job.

## Decisions

1. **Status derivado, não persistido.** `once` inativo sem `NextRunAt` é "encerrado"; não adicionamos um campo de status. Alternativa rejeitada: novo estado no banco, que exigiria migração e não resolveria o botão.
2. **Retomar recorrente recalcula o próximo run no store.** `ResumeJobByOwnerAndID` usa `computeNextRunInLocation` quando `NextRunAt` é nil. Alternativa rejeitada: ativar e deixar o scheduler descobrir, o que nunca aconteceria porque a fila exige `next_run_at`.
3. **Retomar `once` concluído falha.** O store retorna erro antes de ativar; o CLI/Telegram mostram a mensagem. Alternativa rejeitada: ativar sem agendamento, que deixaria um job "ativo" que nunca roda.
4. **Ação condicional no menu.** O botão "Retomar" aparece para recorrentes mesmo sem `next_run_at` e para `once` com próximo run; não aparece para `once` encerrado. Alternativa rejeitada: mostrar o botão sempre e falhar no clique.
5. **Legenda e ícone.** `⏹️ encerrado` diferencia de `⏸️ pausado`; o detalhe adiciona a instrução de recriação.

## Risks / Trade-offs

- [Cron inválido ao retomar] → o store retorna erro e o job permanece inativo; o usuário pode editar/criar outro.
- [Job `once` com `NextRunAt` nil por dado legado] → é tratado como concluído; não há como saber se deveria rodar. A instrução de recriar é conservadora.
- [Ícone a mais na legenda] → melhora o diagnóstico; o menu continua curto.

## Migration Plan

Nenhuma migração. Deploy do binário; jobs existentes passam a exibir "encerrado" quando aplicável. Rollback: o comportamento anterior volta; nenhum dado muda.

## Open Questions

Nenhuma.