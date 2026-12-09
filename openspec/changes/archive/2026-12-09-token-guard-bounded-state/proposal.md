## Why

O `TokenGuard` guarda estado por sessão num mapa que só é limpo por `Reset`.
Sessões que deixam de ser usadas — ou muitas conversas curtas num daemon com
longo uptime — nunca chamam `Reset`, pelo que o mapa cresce indefinidamente
(AUR-006). Além disso, `largeTurnsBeforeCompact(policy)` ignora a policy e
devolve sempre a constante 3, pelo que o limiar não é configurável.

## What Changes

- Limitar o mapa de tracking do `TokenGuard` e despejar a entrada usada há mais
  tempo quando o limite for atingido (sem depender de `Reset`).
- Ler o número de leituras consecutivas sem redução da `LifecyclePolicy`
  (`LargeTurnsBeforeCompact`), com default 3 quando ausente.
- Expor `session_lifecycle.large_turns_before_compact` na configuração, com
  normalização e validação.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `long-session-ux`: o estado do TokenGuard passa a ser limitado e o limiar de
  compactação passa a ser configurável.

## Impact

`internal/session/token_guard.go`, `internal/session/lifecycle.go`,
`internal/config/config.go` e testes de ambos os pacotes.