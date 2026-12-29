# Tasks — cron-approval-notice

Estado: implementada localmente em `feature/cron-mcp-tool-grants`, sem push e sem deploy. Validação real no Telegram não feita.

- [x] Detecção: trigger de definição, `discardMismatchedApproval`, `revokeApprovedCwdGrant`; remoção nunca desfeita por falha do aviso.
- [x] Tabela `cron_approval_notices` no esquema principal, antes dos gatilhos; sem chave estrangeira.
- [x] Limpeza na exclusão do job (gatilho próprio).
- [x] Reativação de linha já enviada por nova invalidação; linha órfã não notifica job com aprovação.
- [x] Fila filtrada por job ativo, devido e sem aprovação; sem desistência; backoff com teto de 1 h.
- [x] Envio marcado mesmo com poll cancelado (entrega pelo menos uma vez).
- [x] Destino do job; conversa privada após 3 falhas em grupo.
- [x] Sem aviso junto de cartão de ativação.
- [x] Adaptador do Telegram com teste de transporte falso.
- [ ] Encerramento: aguardar o poller de avisos no desligamento (fora de escopo, ver design).
- [ ] Validação real no Telegram, em grupo e no privado (depois do deploy).
