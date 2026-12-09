## Why

A revisão de 2026-11 confirmou lacunas médias de paridade entre Telegram e
Desktop/TUI (AUR-012, AUR-014, AUR-015): o Desktop usa `os.Getuid()` em vez da
persona canónica, o aviso de sessão interrompida só existe no Telegram e o bot
pode tentar notificar IDs locais negativos, e um guard global impede execuções
concorrentes em sessões locais diferentes. As AUR-014/015 foram entregues na
Slice 1 (v0.60.0); a AUR-012 foi transferida para `desktop-improvements`. As
restantes hipóteses (AUR-020/022/023) exigem repro/medição antes de virarem
código.

## What Changes

- **Slice 1 — identidade:** todas as listagens/leituras de sessão do Desktop
  passam a usar `tuiPersonaUserID(a)` em vez de `os.Getuid()`.
- **Slice 1 — aviso de sessão fria:** o Telegram deixa de notificar IDs locais
  (TUI/Desktop, negativos); o Desktop passa a expor o estado frio/interrompido da
  sessão seleccionada e a mostrar um aviso informativo, sem retomar sozinho.
- **Slice 2 — transferida:** a concorrência por sessão (AUR-012) passou para
  `desktop-improvements`, capability `desktop-session-control`.
- **Deferido:** AUR-020, AUR-022 e AUR-023 ficam em repro/medição, sem código.

## Capabilities

### New Capabilities

- `desktop-session-parity`: identidade canónica e aviso de sessão fria no
  Desktop/TUI.

### Modified Capabilities

None.

## Impact

`cmd/aurelia/tui_session_handler.go`, `internal/telegram/resume_notice.go`,
`internal/session/store.go` (leitura de estado sem touch),
`desktop/src/App.svelte`, `desktop/src/lib/types.ts` e testes de ambos os lados.