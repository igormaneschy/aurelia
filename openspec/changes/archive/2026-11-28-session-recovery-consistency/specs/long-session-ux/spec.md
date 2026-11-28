## ADDED Requirements

### Requirement: Long-session nudge claimed only after delivery and evaluated at startup

O nudge único de longa sessão MUST ser marcado (claimed) apenas DEPOIS de
`SendText` bem-sucedido; se a entrega falha, o claim MUST ser libertado (o
aviso único não se perde). A elegibilidade do nudge MUST ser avaliada no
arranque (incl. cold restart), não apenas no próximo turno activo com stats.

#### Scenario: delivery failure does not lose the one-shot nudge

- **GIVEN** um nudge elegível
- **WHEN** `SendText` falha
- **THEN** o nudge não é consumido silenciosamente
- **AND** pode ser reentregue numa tentativa posterior

#### Scenario: cold restart evaluates nudge at startup

- **GIVEN** um daemon reiniciado frio com sessão elegível
- **WHEN** o arranque é concluído
- **THEN** a elegibilidade do nudge é avaliada no arranque
- **AND** não fica dependente de um turno activo posterior com stats

### Requirement: Session touch state persists across restart

Actualizações de `lastSeen`/`cwdSeen` (touch em leituras) MUST ser persistidas
com disciplina (recomendado: persistência limitada/throttled para conter volume
de escrita, reutilizando o snapshot serializado existente); um restart após
touch sem write explícito MUST NOT perder esse estado.

#### Scenario: restart after touch without write

- **GIVEN** `lastSeen`/`cwdSeen` actualizados numa leitura sem write explícito
- **WHEN** o daemon reinicia
- **THEN** o estado actualizado é preservado

#### Scenario: touch persistence does not corrupt the snapshot

- **GIVEN** persistência de touch activa
- **WHEN** reads e writes/GC concorrem
- **THEN** o snapshot permanece consistente
- **AND** nenhuma actualização de touch é silenciosamente descartada por corrupção
