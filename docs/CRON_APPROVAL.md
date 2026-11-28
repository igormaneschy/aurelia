# Cron: revisão e autorização

> Em validação live na change `cron-execution-approval`. O fluxo abaixo já está
> no daemon do NAS, mas a change ainda não foi promovida para `main`.

Jobs do cron precisam de revisão antes da execução. O diretório `--cwd`, o
conteúdo do prompt, um perfil de agente ou argumentos do CLI não são aprovação.
Jobs existentes também precisam ser revisados novamente.

1. Crie o job pelo Telegram ou pelo CLI. Guarde o ID completo. Jobs criados
   pelo CLI precisam de `--owner-user-id` ou de um dono padrão configurado;
   sem dono, o job não pode ser revisado e não é criado.
2. Em conversa **privada** com o bot, envie `/cron review <id completo>`.
3. Confira tarefa, horário/fuso, destinatário, diretório, modelo/provider e
   permissões antes de pressionar o botão. A confirmação expira em cinco
   minutos e só o dono pode aprovar. Alterar a definição, o modelo ou a
   política requer nova revisão.
4. Consulte `/cron list` no Telegram (ou `aurelia cron list` no CLI) para ver
   se existe uma revisão registrada. O sistema verifica novamente a autorização
   no momento da execução; uma revisão registrada não garante que a política
   ainda coincida.
5. Para revogar, envie `/cron revoke <id completo>` em conversa privada. Um
   job pontual que aguardou aprovação pode ser executado logo após a aprovação
   se o horário solicitado já tiver passado.

Agentes com `schedule` definido são registrados no cron pelo daemon e também
exigem revisão: o job recebe o dono padrão configurado
(`default_owner_user_id` ou o primeiro usuário permitido) e aparecem como
`review-pending` no `/cron list`, mas nunca são aprovados automaticamente. Se
não houver dono padrão, o agente não é registrado e um aviso é registrado no log.
Jobs internos sem chat de entrega aparecem na revisão como “sem entrega no
Telegram (job interno)” e continuam exigindo aprovação.

A aprovação vincula a tarefa, o modelo/provider, as permissões efetivas, o
diretório e o destinatário. Persona, prompt do agente e memória global montados
pelo daemon não fazem parte da autorização: mudanças neles não invalidam a
revisão. Já mudanças de modelo/provider, ferramentas, perfil, modo de política,
diretório ou definição do job exigem nova revisão.

O ponto de início da execução é a confirmação transacional do despacho. Pausar
ou revogar **antes** desse ponto impede o despacho; após ele, a execução já em
curso não é cancelada. Uma falha depois desse ponto e antes do envio ao bridge
pode provocar uma nova tentativa; operações externas não têm garantia de
execução exatamente uma vez.

Nesta primeira versão, ferramentas MCP e nomes de ferramentas desconhecidos
são bloqueados para jobs de cron; o bridge pode acrescentar as ferramentas web
`code_search`, `fetch_content` e `get_search_content`, salvo se negadas. Essas
ferramentas têm acesso à rede. Esta é uma confirmação de produto, não uma
barreira contra código malicioso com acesso local ao daemon ou ao seu banco.
O ai-jail do NAS permanece uma proteção adicional contra acidentes, não um
sandbox completo contra código hostil.
