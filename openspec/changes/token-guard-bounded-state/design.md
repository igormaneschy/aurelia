## Context

Ver `proposal.md`. O `TokenGuard` é partilhado entre Telegram e TUI e vive
enquanto o daemon estiver activo. `Evaluate` já limpa a entrada quando o
contexto desce abaixo do limiar de atenção ou após rotação, mas sessões que
simplesmente deixam de aparecer ficam no mapa para sempre. `largeTurnsBeforeCompact`
recebe a policy e descarta-a (`_ = policy`).

## Goals / Non-Goals

**Goals:**

- Garantir que o mapa de tracking tem um limite superior fixo.
- Preferir manter as sessões activas quando é preciso despejar estado.
- Tornar o limiar de compactação configurável sem alterar o default.

**Non-Goals:**

- Introduzir goroutines, tickers ou expiração baseada em relógio de parede.
- Alterar os limiares percentuais de contexto (`warn_context_pct`,
  `emergency_rotate_context_pct`).
- Persistir o estado do TokenGuard entre reinícios do daemon.

## Decisions

1. **Limite fixo com despejo LRU.** `maxTokenGuardEntries = 256` e um contador
   lógico (`useSeq`) por entrada. Antes de inserir uma chave nova no limite,
   remove-se a entrada com `lastUseSeq` mais baixo. Alternativa: TTL com
   `time.Now`; rejeitada porque exige relógio injectável nos testes e não é
   necessária numa estrutura tan pequena. Alternativa: despejar ao acaso;
   rejeitada porque pode perder a sessão activa.
2. **Política explícita com fallback.** `LifecyclePolicy.LargeTurnsBeforeCompact`
   é preenchido a partir de `session_lifecycle.large_turns_before_compact`;
   zero significa "usar o default", tal como nos restantes campos normalizados.
3. **Normalização antes da validação.** `normalizeFileConfig` preenche o default
   quando o campo falta ou é <= 0; `Validate` rejeita <= 0 em configs
   explícitas, seguindo o padrão de `compact_after_input_tokens`.

## Risks / Trade-offs

- [Despejar uma sessão que ainda está viva] → o LRU preserva as mais recentes e
  o custo de perder o histórico de stall é apenas recomeçar a contagem.
- [256 entradas serem poucas] → cada entrada é pequena (~24 bytes) e o limite
  acomoda muito mais sessões do que as activas num daemon doméstico.