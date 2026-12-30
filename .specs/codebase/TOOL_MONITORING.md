# Tool Monitoring

> Documentação técnica do subsistema de monitoramento de tool calls no `internal/pipeline`.
> Criado em Junho 2026 após discussão de design sobre loop detection, heartbeat e AddToolEvent.

## Problema

Runs de longa duração com muitas tool calls eram silenciosas: o utilizador não sabia se o modelo
estava a trabalhar, em loop ou simplesmente parado. Sem feedback proactivo, timeouts de 30 min
surgiam sem aviso, e sessões com loops custavam tokens sem entregar resultado.

## Componentes

### 1. `toolCallTracker` — Contagem passiva de tool calls

**Ficheiro:** `tool_monitoring.go`

Conta as tool calls cumulativas de cada run (`tool_use`) para `/status` e para o heartbeat.
Desde o LT1 a contagem é **passiva**: nenhum número de tool calls (20, 50, 100 ou um
`tool_budget` legado) envia `steer` ao modelo nem mensagem ao utilizador. O tracker não
tem limiares nem canal de saída. Execuções longas e produtivas são governadas pelo watchdog
de liveness (`liveness_timeout.go`), não por contagem.

Os únicos avisos ao modelo vêm do `loopDetector` (padrões repetitivos, abaixo).

---

### 2. `loopDetector` — Padrões repetitivos

**Ficheiro:** `tool_monitoring.go`

Mantém um ring buffer circular das últimas `loopDetectorWindow=12` tool calls.
Cada entrada é um `toolCallSnapshot{name, inputFp}` onde `inputFp` é o JSON dos
argumentos truncado em 200 chars.

**Padrões detectados:**

| Padrão | Descrição | Limiar |
|---|---|---|
| Consecutive repeat | Mesma tool+input N vezes seguidas | `loopRepeatThreshold=3` |
| Ping-pong | A-B-A-B com mesmos inputs | `loopPingPongLength=4` |
| Tool spiral | Só tools com prefixo "read" nas últimas N calls | `loopOnlyReadLength=8` |

**Detecção de spiral:** usa `strings.HasPrefix(strings.ToLower(name), "read")` — 
case-insensitive e match por prefixo, cobrindo `Read`, `ReadFile`, `read_file`, etc.

**Reset por turn:** o campo `warned bool` é resetado no início de cada novo turn
(chamada a `ResetForNewTurn()` no case `result` de `ProcessBridgeEvents`). Isto
garante que um segundo loop numa sessão longa também emite aviso.

**Em caso de detecção:**
1. Telegram: `"🔁 Vou consolidar o que já encontrei para evitar repetição."`
2. Steer: menciona o nome da tool em loop, inclui até 3 tools recentes distintas
   como contexto, e pede ao modelo para parar e resumir
3. Observabilidade: grava evento warn `loop_detected` com o tipo do padrão
   (`consecutive_repeat`, `ping_pong` ou `tool_spiral`)

---

### 3. Heartbeat Monitor — Silêncio prolongado

**Ficheiro:** `pipeline.go:heartbeatMonitor`

Goroutine independente que detecta períodos sem tool_use events (modelo a raciocinar
sem usar ferramentas).

| Constante | Valor |
|---|---|
| `heartbeatInterval` | 10s (tick do ticker) |
| `heartbeatThreshold` | 15s (sem tool_use → envia mensagem) |
| `heartbeatToolThreshold` | 8 (a cada 8 beats inclui elapsed) |

**Fluxo:**
```
toolUseSignal ch ──► reset lastTool timer
ctx.Done()    ──► stop goroutine
ticker (10s)  ──► se since(lastTool) ≥ 15s → sendText heartbeat
```

**Formato da mensagem:**
- Normal: `"⏱️ 25s — Ainda estou processando."`
- Com elapsed (beats múltiplos de 8): `"⏱️ 4m10s — Ainda estou trabalhando no pedido. Vou consolidar o progresso em breve."`

---

### 4. `AddToolEvent` — Integração com nudgeBuffer

**Ficheiro:** `turn_lifecycle.go:afterSuccessfulTurn`

Após um turn bem-sucedido, o tool summary do run (lista de tools usadas, ex:
`"Read, Write, Bash → [ok]", "Read, Grep"`) é propagado para o `nudgeBuffer`
via `AddToolEvent`. Isto permite ao sistema de nudges considerar o padrão de
tools usadas na sessão ao decidir sugestões proactivas.

**Regra:** só chama `AddToolEvent` se o summary não for vazio. A chamada
acontece antes de `AfterTurnNudge` para que o nudge engine já veja os dados.

---

## Wiring em `ProcessBridgeEvents`

```
case "tool_use":
    toolTracker.increment()               // contagem passiva, sem steer
    loopDetect.record(toolName, ev.Input) // loops + loop_detected event
    toolUseSignal <- struct{}{}            // heartbeat reset
    recordPipelineEvent(...)              // observability

case "result":
    loopDetect.ResetForNewTurn()          // reset warned para próximo turn
    → handleResultEvent
```

## Thresholds e tuning

Não há limiar de contagem de tool calls. A chave `tool_budget` de agentes e perfis continua
aceite pelos decoders YAML, mas é ignorada em runtime. Valores que ainda governam o
monitoramento:

```go
// pipeline.go
heartbeatInterval         = 10 * time.Second
heartbeatThreshold        = 15 * time.Second
heartbeatToolThreshold    = 8

// tool_monitoring.go
loopDetectorWindow  = 12
loopRepeatThreshold = 3
loopPingPongLength  = 4
loopOnlyReadLength  = 8
```

## Estado ao vivo em `/status`

Durante um run ativo, o pipeline mantém um snapshot user-scoped por
`chatID:threadID:userID` com:

- total de tool calls do run atual;
- se loop já foi detectado neste turno;
- até 5 tools recentes distintas.

O comando `/status` mostra esse bloco apenas quando há um run ativo com tools.
O snapshot é limpo no fim de `executeAsync`, e é intencionalmente não persistido.

## Decisões de design relevantes

### Por que steer e não cancel?

`steer` (usado pelo `loopDetector` em padrões repetitivos) injeta uma mensagem no contexto do modelo sem interromper a execução. A contagem de tool calls não envia steer desde o LT1.
Cancelar seria destrutivo — o modelo pode estar genuinamente perto de concluir.
O steer é a forma menos invasiva de reorientar o comportamento.

### Por que `tool_budget` deixou de ser um limiar?

Limiares de contagem interrompiam o modelo em runs produtivas (por exemplo, 120 leituras
distintas) sem sinal de problema. Desde o LT1 a contagem não intervém. A chave `tool_budget`
continua aceita nos YAML de agentes e perfis, sem erro de carregamento, mas não altera o
comportamento. Reintroduzir um limite de contagem exige nova decisão de produto; o teto de
segurança por tempo previsto no LT2 é um mecanismo separado.

### Por que ring buffer e não slice crescente?

O ring buffer tem memória O(1) fixa independentemente da duração do run.
Um slice crescente teria custo proporcional ao número de tool calls, que pode
chegar às centenas. O custo de detectar loops nas últimas 12 calls é negligível.
