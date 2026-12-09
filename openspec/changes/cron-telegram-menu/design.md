## Context

O padrão do `/model` usa `menu.Data(text, unique, data...)`, um handler específico para o prefixo único e um catch-all para callbacks desconhecidos. O `/cron` atual expõe comandos de texto e uma lista textual. O store/Service já oferecem listagem owner-scoped e mutações (pause/resume/delete), então a mudança é de superfície Telegram.

## Goals / Non-Goals

**Goals:**

- Menu inline owner-scoped, paginado e com detalhe por job.
- Ações de pausar/retomar, revisar/revogar, excluir com confirmação, atualizar, voltar e fechar.
- Callback curto e estável para qualquer ID de job.
- Revisão/revogação restritas ao privado, como hoje.
- Códigos de criação e o CLI inalterados.

**Non-Goals:**

- Criar jobs por botão (texto continua necessário).
- Mudar autorização, fingerprints, execução ou schema do cron.
- Aprovar/revogar fora do fluxo existente.
- Editar prompt/agenda/cwd pelo menu; a criação/edição continua via comandos/CLI.

## Decisions

1. **Handler único `\fcron_menu` com payload `action|token`.** O padrão do telebot anexa o prefixo único ao callback; o handler separa a ação do token. Alternativa rejeitada: um handler por ação, que multiplica registros e nomes.
2. **Token curto de 8 hex (SHA-256 do job ID).** Mantém o callback abaixo de 64 bytes mesmo para `scheduled-agent-<nome>` longo. O handler resolve o token dentro da lista owner-scoped; o ID completo aparece no detalhe. Alternativa rejeitada: ID completo no callback, que estoura o limite para agentes agendados.
3. **Menu e ações sempre owner-scoped.** A lista vem de `ListJobsByOwner`; cada ação resolve o token na lista do remetente e usa os métodos owner-scoped existentes. Alternativa rejeitada: confiar no ID do callback.
4. **Revisão/revogação só no privado.** O botão de revisão em grupo vira "Revisar no privado" e o handler recusa sem abrir o fluxo. A aprovação e a revogação continuam usando `ApprovalReviews`.
5. **Exclusão em duas etapas.** O botão "Excluir" abre uma confirmação com o ID/tipo/agenda; só o segundo botão chama `DeleteJobByOwner`.
6. **Stale-safe.** Se o token não resolver, o handler reabre a lista em vez de falhar. Se a mensagem não puder ser editada, o erro é logado e o usuário pode reabrir `/cron`.
7. **Sem Markdown no texto do menu.** O prompt do job é texto livre; usar texto plano evita quebra de formatação e injeção de markup. Emojis identificam estado.

## Risks / Trade-offs

- [Colisão do token de 8 hex] → 32 bits; para a quantidade de jobs de um owner o risco é desprezível. O detalhe mostra o ID completo e a lista é pequena.
- [Mensagem de callback antiga] → cada ação recarrega o job/lista; se não existir, volta para a lista.
- [Grupo vs. privado] → pause/resume/delete funcionam no grupo; review/revoke mostram instrução para o privado.
- [Edição de mensagem expirada] → o erro é devolvido ao telebot/log; o usuário reabre `/cron`.
- [Muitos jobs] → paginação de 8 por página; refresh e navegação evitam mensagens gigantes.

## Migration Plan

Nenhuma migração de dados. Deploy do binário; `/cron` passa a abrir o menu. Os comandos de texto e o CLI continuam aceitos. Rollback: o binário anterior volta à lista textual; nenhum dado muda.

## Open Questions

Nenhuma que altere o desenho.
