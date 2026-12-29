# Tasks — cron-approval-notice

Estado: implementada localmente em `feature/cron-mcp-tool-grants`, sem push e sem deploy. Validação real no Telegram não feita.

- [x] Detecção: trigger de definição, `discardMismatchedApproval`, `revokeApprovedCwdGrant`.
- [x] Tabela aditiva `cron_approval_notices` e upgrade do trigger testado em banco antigo.
- [x] Fila filtrada por job ativo e devido; sem desistência; backoff com teto de 1 h.
- [x] Destino do job; conversa privada após 3 falhas em grupo.
- [x] Sem aviso junto de cartão de ativação.
- [x] Adaptador do Telegram com teste de transporte falso.
- [ ] Encerramento: aguardar o poller de avisos no desligamento (fora de escopo, ver design).
- [ ] Validação real no Telegram, em grupo e no privado.
