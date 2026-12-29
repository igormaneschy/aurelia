# Tasks — cron-approval-notice

Estado: implementada e publicada em v0.74.0 (PR #157). Validação real no Telegram: privado feita; grupo e os casos abaixo pendentes.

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
- [x] Validação real no Telegram, no privado: falha definitiva de cwd revogou a aprovação; um aviso no privado 21 s após o horário devido; nenhum nas duas datas seguintes; nenhum após reinício.
- [ ] Validação real em grupo e fallback para o privado após 3 falhas (não validado).
- [ ] Retentativa após falha de envio (não validada ao vivo).
- [ ] Aviso por mudança de definição ou de política (não validado ao vivo).
- [ ] Texto do job `once` (não validado ao vivo).
