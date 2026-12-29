# Observability Guide

How to inspect runs, debug errors, and monitor operational metrics in Aurelia.

## Overview

Aurelia's observability layer provides structured logs, durable run timelines,
Telegram debug commands, and local CLI queries — all local-first (SQLite + JSON
logs), no external telemetry dependency.

### Data flow

```
User message → pipeline → RunContext (run_id)
                              ↓
                    run_journal (metadata)
                    run_events  (timeline phases)
                    slog         (structured logs)
                    audit.log   (security decisions)
```

Each run gets a unique `run_id` (UUID) created before Bridge execution. Every
Bridge request, tool use, result, error, timeout, and fallback is recorded as
a structured event in the `run_events` table.

## Where data lives

| Data | Location | Format |
|------|----------|--------|
| Run metadata | `~/.aurelia/data/runlog.db` → `run_journal` table | SQLite |
| Event timeline | same DB → `run_events` table | SQLite |
| Structured logs | stderr (launchd) or `~/.aurelia/logs/aurelia.stderr.log` | JSON (opt-in) |
| Security audit | `~/.aurelia/audit.log` | JSONL |

## Configuration

In `~/.aurelia/config/app.json`:

```json
{
  "log_level": "info",
  "log_format": "text"
}
```

- **`log_level`**: `"debug"`, `"info"` (default), `"warn"`, `"error"`
- **`log_format`**: `"text"` (default, human-readable), `"json"` (machine-parseable)

Example JSON mode:
```json
{
  "log_level": "debug",
  "log_format": "json"
}
```

JSON log output can be filtered with `jq`:
```bash
grep -E '"msg":"observability"' ~/.aurelia/logs/aurelia.stderr.log | jq '{time, msg, run_id, phase}'
```

## CLI debug commands

Run from the command line while the daemon is stopped or from another terminal:

```bash
# Latest run
aurelia debug last

# Latest run as JSON
aurelia debug last --json

# Specific run
aurelia debug run 01HXabcD1234

# Recent errors
aurelia debug errors --limit 20

# Metrics for today
aurelia debug metrics --days 1

# Metrics as JSON
aurelia debug metrics --days 7 --json
```

### Output examples

```
$ aurelia debug last
🔎 Última execução
run: 01HXabcD · status: completed · 5s
user: 123 · chat: -1001234567 · thread: 42
model: kimi/kimi-k2-thinking
cost: $0.0042 · tokens: 1200 in / 300 out
entrypoint: telegram
agent: coder

Timeline:
  14:23:01   telegram_received
  14:23:02   prompt_built
  14:23:03   bridge_request_started
  14:23:05   bridge_system model=kimi-k2-thinking session=abc123
  14:23:06   bridge_tool_use Read
  14:23:07   bridge_tool_result [file content...]
  14:23:08   bridge_result tokens_in=900 tokens_out=280
  14:23:08   run_completed
```

```
$ aurelia debug errors
❌ Últimas 3 execuções com erro:

  run=01HXerr1  status=failed      dur=48s  chat=-1001234567  error=bridge_process_death
  run=01HXerr2  status=timed_out   dur=15m  chat=-1001234567  error=idle_bridge_timeout
  run=01HXerr3  status=failed      dur=2s   chat=-1001234567  error=rate_limit_exceeded
```

```
$ aurelia debug metrics --days 1
📊 Métricas (últimas 24 horas)

  Execuções:     47
  ✅ Completas:  42 (89.4%)
  ❌ Falhas:     3
  ⏰ Timeout:    1
  🛑 Canceladas: 1
  Tokens in:    45000
  Tokens out:   12000
  Custo total:  $0.1870

  Duração p50:  12s
  Duração p95:  45s

  Por Provider:
    kimi         42 (89.4%)
    anthropic     3 (6.4%)
    openrouter    2 (4.3%)

  Por Entrypoint:
    telegram     44 (93.6%)
    cron          3 (6.4%)
```

## Telegram debug commands (owner only)

Available in any chat where Aurelia is active:

```
/debug last        → latest run summary (status, provider, cost, duration)
/debug run <id>    → full metadata + timeline for a specific run
/debug errors      → recent failed/timed-out runs
```

Non-owners receive a permission-denied message.

## /status upgrade

The `/status` command now includes observability details:

```
✅ Última execução: **completed** · `01HXabcD` (5s atrás) · 5s
⚙️ Modelo: **kimi/kimi-k2**
💰 tokens: 1200 in / 300 out · $0.0042
📋 Checkpoint: `Status: completed...`
```

For failed runs:
```
❌ Última execução: **failed** · `01HXxyz9` (30s atrás) · 48s
⚙️ Modelo: **opencode-go/deepseek-v4** ⚠️ fallback
❌ Erro: `bridge_process_death`
📋 Checkpoint: `Status: failed...`
💡 Digite "continua" para retomar de onde parou.
```

## Phase timeline reference

The `run_events` table records these phases during a run:

| Phase | When | Level |
|-------|------|-------|
| `bridge_request_started` | Before Bridge execution | info |
| `bridge_system` | Bridge system event (model, tools) | info |
| `bridge_tool_use` | Each tool call | info |
| `bridge_tool_result` | Each tool result | info |
| `session_lifecycle` | Lifecycle decision + per-turn stats outcome | info |
| `bridge_result` | Terminal result (tokens, cost) | info |
| `run_completed` | Run completed successfully | info |
| `run_failed` | Run terminated with error | error |
| `run_timed_out` | Max execution or idle timeout | error |
| `run_canceled` | User cancelled | info |
| `bridge_execute_error` | Bridge execution error | error |
| `bridge_process_death` | Bridge process exited | error |
| `retry_started` | Retry after process death | warn |
| `retry_failed` | Retry attempt failed | error |
| `fallback_started` | Fallback to secondary provider | warn |
| `fallback_result` | Fallback completed | warn |

## Lifecycle stats telemetry

Antes de cada query interactiva com sessão existente, o lifecycle chama
`get-session-stats` (timeout 15s) para decidir sobre contexto/compaction. Isso é
um fluxo diferente do `/usage` e do painel TUI, que recolhem stats on-demand. O
evento `session_lifecycle` registra o resultado limitado dessa recolha:

| Campo | Significado |
|---|---|
| `stats_attempted` | A recolha correu (sessão com `session_file`) |
| `stats_ok` | A recolha devolveu stats utilizáveis |
| `stats_ms` | Duração da chamada `GetSessionStats` em ms, incluindo espera/fila no bridge, limitada (só quando tentada); não é a duração do turno |
| `stats_err` | `timeout`, `bridge_error`, `session_missing` (sessão explícita não retomável: não encontrada ou conteúdo que não é sessão válida) ou `nil` (legado: não é mais produzido; linhas antigas continuam válidas); texto cru fica no journal |

Uma falha é fail-open: a decisão usa os sinais do store e o TokenGuard não escala
com contexto desconhecido. A linha de base abaixo usa somente eventos já
persistidos em `run_events`; eventos são gravados em lote na conclusão do run
(`Complete`/`RecordEvents`), então runs ainda não finalizados podem não aparecer.
Não se infere estado ou atividade a partir de `run_journal.status`.

### Baseline reproduzível (AUR-005)

A medição usa uma janela UTC fechada/half-open `:start`–`:end` de 24–48 h,
filtrando `phase='session_lifecycle'`, `ts >= :start AND ts < :end` e
`json_extract(metadata_json,'$.stats_attempted') = 1`. Somente `stats_ms`,
`stats_ok` e `stats_err` são extraídos; nenhum prompt, ID, caminho, mensagem ou
texto cru de erro é selecionado. Os contadores `invalid_*` validam tipo, faixa
(`stats_ms` entre 0 e 100000000) e allowlist a partir desses três campos, sem
expor valores brutos.

**Percentis e insuficiência:** nearest-rank determinístico, 1-based após ordenar
os valores, com `índice = ceil(q * N)`. Se a janela tiver zero eventos tentados
ou não houver valores válidos de `stats_ms` (`N = 0`), declarar
`amostra insuficiente` e não calcular p50/p95 nem estimar valores. Reportar
sempre `N` junto dos percentis; amostra pequena não autoriza conclusão de
otimização.

Conexão e consulta executadas (repetir exatamente para a mesma janela):

```bash
DB="$HOME/.aurelia/data/runlog.db"
sha256sum "$DB"   # arquivo principal; não cobre -wal/-shm

run_baseline() {
  sqlite3 "file:$DB?mode=ro" <<'SQL_BASE'
.headers on
.mode list
.separator |
PRAGMA temp_store=MEMORY;
.parameter init
.parameter set :start 1797292800
.parameter set :end 1797465600
PRAGMA query_only=ON;
PRAGMA query_only;
WITH params AS (
  SELECT :start AS start_ts, :end AS end_ts
),
filtered AS (
  SELECT
    json_extract(e.metadata_json, '$.stats_ms') AS ms_raw,
    json_extract(e.metadata_json, '$.stats_ok') AS ok,
    json_extract(e.metadata_json, '$.stats_err') AS err
  FROM run_events AS e
  JOIN params AS p ON e.ts >= p.start_ts AND e.ts < p.end_ts
  WHERE e.phase = 'session_lifecycle'
    AND json_extract(e.metadata_json, '$.stats_attempted') = 1
),
samples AS (
  SELECT CAST(ms_raw AS INTEGER) AS ms
  FROM filtered
  WHERE typeof(ms_raw) IN ('integer', 'real')
    AND ms_raw >= 0
    AND ms_raw <= 100000000
),
counts AS (
  SELECT
    (SELECT COUNT(*) FROM filtered) AS attempts,
    (SELECT COUNT(*) FROM filtered WHERE ok = 1) AS successes,
    (SELECT COUNT(*) FROM filtered WHERE ok = 0) AS failures,
    (SELECT COUNT(*) FROM filtered WHERE err = 'timeout') AS timeout,
    (SELECT COUNT(*) FROM filtered WHERE err = 'bridge_error') AS bridge_error,
    (SELECT COUNT(*) FROM filtered WHERE err = 'session_missing') AS session_missing,
    (SELECT COUNT(*) FROM filtered WHERE err = 'nil') AS nil,
    (SELECT COUNT(*) FROM filtered WHERE ok IS NULL OR ok NOT IN (0, 1)) AS invalid_ok,
    (SELECT COUNT(*) FROM filtered WHERE err IS NOT NULL
      AND err NOT IN ('timeout', 'bridge_error', 'session_missing', 'nil')) AS invalid_err,
    (SELECT COUNT(*) FROM filtered WHERE ms_raw IS NULL
      OR typeof(ms_raw) NOT IN ('integer', 'real')
      OR ms_raw < 0 OR ms_raw > 100000000) AS invalid_ms,
    (SELECT COUNT(*) FROM samples) AS n_ms
),
ranked AS (
  SELECT ms, ROW_NUMBER() OVER (ORDER BY ms) AS rn
  FROM samples
)
SELECT
  c.attempts,
  c.successes,
  c.failures,
  c.timeout,
  c.bridge_error,
  c.session_missing,
  c.nil,
  c.invalid_ok,
  c.invalid_err,
  c.invalid_ms,
  c.n_ms AS n_ms,
  CASE WHEN c.n_ms = 0 THEN NULL
       ELSE (SELECT ms FROM ranked WHERE rn = (50 * c.n_ms + 99) / 100) END AS p50_ms,
  CASE WHEN c.n_ms = 0 THEN NULL
       ELSE (SELECT ms FROM ranked WHERE rn = (95 * c.n_ms + 99) / 100) END AS p95_ms,
  CASE WHEN c.n_ms = 0 THEN 'insufficient' ELSE 'ok' END AS sample_status
FROM counts AS c;
SQL_BASE
}

out1=$(run_baseline)
out2=$(run_baseline)
[ "$out1" = "$out2" ] && echo baseline_equal=yes

sha256sum "$DB"   # arquivo principal; não cobre -wal/-shm
```

Consulta de cobertura executada na mesma URI `mode=ro` e com
`PRAGMA query_only=ON` (depois dos mesmos `.parameter`):

```sql
WITH params AS (SELECT :start AS start_ts, :end AS end_ts)
SELECT
  (SELECT COUNT(*) FROM run_events) AS run_events_total,
  strftime('%Y-%m-%dT%H:%M:%SZ', (SELECT MIN(ts) FROM run_events), 'unixepoch') AS min_ts_utc,
  strftime('%Y-%m-%dT%H:%M:%SZ', (SELECT MAX(ts) FROM run_events), 'unixepoch') AS max_ts_utc,
  (SELECT COUNT(*) FROM run_events AS e, params AS p
    WHERE e.phase='session_lifecycle' AND e.ts >= p.start_ts AND e.ts < p.end_ts) AS lifecycle_in_window,
  (SELECT COUNT(*) FROM run_events AS e, params AS p
    WHERE e.phase='session_lifecycle' AND e.ts >= p.start_ts AND e.ts < p.end_ts
      AND json_extract(e.metadata_json,'$.stats_attempted') = 1) AS attempted_in_window,
  strftime('%Y-%m-%dT%H:%M:%SZ', (
    SELECT MIN(e.ts) FROM run_events AS e, params AS p
    WHERE e.phase='session_lifecycle' AND e.ts >= p.start_ts AND e.ts < p.end_ts
      AND json_extract(e.metadata_json,'$.stats_attempted') = 1), 'unixepoch') AS attempted_min_ts_utc,
  strftime('%Y-%m-%dT%H:%M:%SZ', (
    SELECT MAX(e.ts) FROM run_events AS e, params AS p
    WHERE e.phase='session_lifecycle' AND e.ts >= p.start_ts AND e.ts < p.end_ts
      AND json_extract(e.metadata_json,'$.stats_attempted') = 1), 'unixepoch') AS attempted_max_ts_utc;
```

**Evidência (2026-12-17, UTC).** Coleta somente leitura no runlog persistido do
NAS; nenhum banco local foi usado.

- Janela UTC half-open de 48 h: `[2026-12-15T00:00:00Z, 2026-12-17T00:00:00Z)`
  (`:start=1797292800`, `:end=1797465600`).
- Cobertura: `run_events_total=5399`; `min_ts=2026-11-17T19:09:19Z`;
  `max_ts=2026-12-16T21:44:43Z`; `lifecycle_in_window=39`;
  `attempted_in_window=35`; eventos tentados entre
  `2026-12-15T18:44:53Z` e `2026-12-16T21:44:21Z`. Esses timestamps descrevem
  apenas eventos persistidos; não se infere atividade ou inatividade.
- Agregado: `tentativas=35`, `sucessos=35`, `falhas=0`
  (`timeout=0`, `bridge_error=0`, `nil=0`; esta execução é anterior à classe `session_missing`, que não aparece nela); integridade `invalid_ok=0`,
  `invalid_err=0`, `invalid_ms=0`; `N=35`; `p50=116 ms` (18º de 35);
  `p95=230 ms` (34º de 35); `sample_status=ok` (não insuficiente).
- Reexecuções: duas execuções independentes na mesma janela devolveram
  agregados idênticos (`baseline_equal=yes`).
- Somente leitura: `PRAGMA query_only` retornou `1` (verificação); URI `mode=ro`;
  apenas `SELECT` e os pragmas de sessão `PRAGMA temp_store=MEMORY` e
  `PRAGMA query_only=ON`; nenhuma migração, schema ou configuração foi alterada.
  SHA256 do arquivo principal antes/depois idêntico:
  `52765b92f57577497e952bedeabe3193993a20b5f1d4c5a2105bd696d60459cd`.
  O hash cobre apenas o arquivo principal `runlog.db`, não `-wal`/`-shm`.
- Escopo: N=35 é modesto (p95 é o 34º de 35 valores) e os números medem apenas
  a chamada `GetSessionStats` nos eventos persistidos da janela; não medem turnos
  nem autorizam inferir atividade, otimização, cache ou mudança de timeout.

## Continuity scan telemetry (AUR-108)

O scan pré-turno de evidência de handoff em `rememberContinuityBeforeTurn` é
medido com um único registro `slog.Info` (`msg="continuity pre-turn scan"`)
emitido por scan, antes de qualquer otimização. A instrumentação é somente
agregada: não persiste estado, não cria cache e não lê nem consome o handoff
além do scan limitado existente.

### Contrato de telemetria

Campos permitidos (exatamente estes seis):

| Campo | Tipo | Significado |
|---|---|---|
| `duration_ms` | inteiro | duração do scan em milissegundos (`>= 0`) |
| `bytes_read` | inteiro | bytes lidos na janela limitada (64 entradas / 1 MiB) |
| `entries_read` | inteiro | entradas JSONL decodificadas na janela |
| `truncated` | booleano | `true` se a janela excedeu 64 entradas ou 1 MiB |
| `outcome` | string | `confirmed`, `none` ou `unknown` |
| `errors` | inteiro | `0` ou `1` (scan retornou erro inconclusivo) |

Nunca registrar caminho de sessão, workspace/projeto, chat/user, prompt,
identificador de sessão/entrada, origem ou corpo de handoff. O mecanismo é o
log estruturado já existente (`slog`: texto por padrão, incluindo o daemon no
NAS via `journalctl -o cat`; JSON quando `log_format="json"`), sem contador em
memória nem armazenamento novo. Exemplo sintético do formato real do handler
`slog.NewTextHandler` (uma linha por registro):
`time=2026-12-19T16:12:15.123Z level=INFO msg="continuity pre-turn scan" duration_ms=17 bytes_read=234 entries_read=4 truncated=false outcome=confirmed errors=0`;
o handler JSON emite os mesmos campos como objeto JSONL. Em truncamento o scan
mantém o limite e retorna `unknown`; leitura repetida permanece somente leitura
e sem cache.

### Janela, agregação e regra de decisão

- Janela de observação: 24–48 h UTC half-open `[start, end)`, com mínimo de 100
  registros de scan (`sample_status="ok"` somente com `N >= 100`).
- Agregados permitidos: `p50`/`p95` de `duration_ms` (nearest-rank 1-based,
  `índice = ceil(q * N)`), totais de `bytes_read` e `entries_read`, contagem de
  `truncated`, contagem de `outcome` (`confirmed`/`none`/`unknown`) e total de
  `errors`. Com `N = 0` ou `N < 100`, declarar `amostra insuficiente` e não
  calcular p50/p95.
- Regra de decisão: somente autorizar otimização futura (ex.: cache ou redução
  de leitura) se a amostra suficiente mostrar custo mensurável de latência,
  truncamento ou volume. Sem essa evidência, registrar `sem evidência para
  otimizar` e manter o comportamento atual; qualquer otimização exige nova
  change/proposal.

### Consulta reproduzível (testada com fixture)

O daemon no NAS usa o formato texto padrão do `slog` (salvo
`log_format="json"`); `journalctl --user -u aurelia.service -o cat --no-pager`
entrega uma linha `time=... msg="continuity pre-turn scan" ...` por scan. A
consulta canônica é `scripts/scan_window.py` (no checkout), que aceita linhas
texto do `slog` e JSONL, inclusive misturadas no mesmo arquivo/stream, e
descarta ruído/linhas malformadas sem expor conteúdo:

- aceita somente registros cujo `msg` seja exatamente
  `continuity pre-turn scan`, com os seis campos do contrato e tipos válidos
  (inteiros não negativos no intervalo de um `int64` assinado, ou seja,
  `0..9223372036854775807`; inclusive `truncated` booleano; no texto,
  `truncated=false` é falso, não string);
- aplica a janela UTC half-open `[start, end)` a partir do `time` de cada
  registro (offsets de fuso são convertidos para UTC; não confia apenas no
  recorte do `journalctl`);
- imprime somente agregados JSON (nenhuma linha, caminho ou campo extra é
  ecoado); campos extras de um registro válido são descartados e o registro
  conta normalmente; linhas inválidas não contam;
- com `N < 100` (incluindo `N = 0`), imprime `duration_ms_p50` e
  `duration_ms_p95` como `null` e `sample_status="amostra insuficiente"`;
  somente com `N >= 100` calcula p50/p95 nearest-rank (`ceil(q * N)`, 1-based);
- erro de leitura do arquivo/entrada ou argumento inválido sai com status
  diferente de zero e sem imprimir `N=0`.

A partir do checkout (por exemplo, no Mac), para um arquivo local texto/JSONL
(ou misto):

```bash
python3 scripts/scan_window.py \
  2026-12-17T00:00:00Z 2026-12-19T00:00:00Z \
  ~/.aurelia/logs/aurelia.stderr.log
```

Do Mac para o journal do NAS (coleta em arquivo antes de agregar; o recorte
`--since/--until` é apenas pré-filtro UTC e a janela exata é aplicada pelo
script). Se `ssh` ou `journalctl` falhar, o comando para antes da agregação —
falha de coleta não é reportada como `N=0`:

```bash
set -euo pipefail
raw=$(mktemp "${TMPDIR:-/tmp}/aurelia-scan-journal.XXXXXX")
trap 'rm -f "$raw"' EXIT
ssh <nas-host> 'journalctl --user -u aurelia.service \
  --since "2026-12-17 00:00:00 UTC" --until "2026-12-19 00:00:00 UTC" \
  -o cat --no-pager' > "$raw"
python3 scripts/scan_window.py \
  2026-12-17T00:00:00Z 2026-12-19T00:00:00Z "$raw"
```

Se o stream for lido via pipe, use um shell com `pipefail` e trate o status do
produtor antes de confiar no agregado; o caminho acima evita mascarar falha do
`journalctl`/`ssh` como zero registros. Um arquivo vazio entregue por coleta
bem-sucedida é o único caso que produz `N=0` por ausência de linhas; falha de
coleta/leitura não imprime agregado. Para validar a consulta e o parser sem
dados live:

```bash
python3 scripts/scan_window_test.py
```

A consulta foi validada com fixtures sintéticas locais em texto, JSONL e
mistos (sem dados live/identificadores) e reexecutada com saída idêntica;
nenhuma coleta de produção foi feita nesta correção.

### Evidência (2026-12-19) — amostra insuficiente (registro histórico)

- Janela registrada: `[2026-12-17T00:00:00Z, 2026-12-19T00:00:00Z)`
  (24–48 h, mínimo 100 scans).
- Limitação original: a instrumentação desta change está apenas na branch
  `feature/continuity-read-efficiency`; não houve deploy nem acesso ao NAS, e
  não existem registros `msg="continuity pre-turn scan"` no daemon ativo.
- Resultado histórico: `N=0` registros na janela; **amostra insuficiente**;
  `p50`/`p95` não calculados; `bytes_read=0`, `entries_read=0`,
  `truncated=0`, `errors=0`.
- Reexecução histórica do comando na mesma janela: mesma saída determinística
  (`sample_status="amostra insuficiente"`). Nenhum dado live foi inventado.
- Correção de coleta (sem nova coleta live): o comando anterior aceitava
  somente JSONL; como o daemon no NAS usa `slog` texto e o `journalctl -o cat`
  entrega linhas texto, aquele `N=0` não distingue ausência de scans de
  incompatibilidade de formato. O histórico acima permanece registrado, mas
  não é evidência de ausência; a amostra continua insuficiente até uma coleta
  futura com `scripts/scan_window.py` após deploy.

### Decisão (AUR-108)

**Evidência (2026-12-20) — coleta live no NAS, v0.70.7.** Primeira coleta
após deploy da instrumentação, somente agregados:

- Build do daemon no NAS: v0.70.7; instrumentação
  `msg="continuity pre-turn scan"` ativa desde
  `2026-12-19T17:44:43.988Z`, cobrindo ~18h26 da janela de 24 h.
- Janela UTC half-open: `[2026-12-19T12:10:33Z, 2026-12-20T12:10:33Z)`.
- 3 amostras brutas válidas confirmadas no contrato de telemetria; totais:
  `bytes_read=888915` e `entries_read=88`; `truncated=0`, `errors=0`,
  `outcome=none=0` e `outcome=unknown=0`.
- `N=3 < 100`: amostra insuficiente; `p50`/`p95` não calculados (`null`).

**Sem evidência para otimizar.** A amostra é insuficiente (`N < 100`, sem
percentis) e não mostra custo mensurável de latência, truncamento ou volume;
`ReadHandoffConfirmation` e o comportamento atual permanecem inalterados, sem
cache, redução de leitura, novo campo persistido ou mudança de protocolo.
Manter sem cache e reavaliar em janela futura válida com `N >= 100`; qualquer
otimização exige nova proposal com evidência suficiente.

Histórico preservado: a seção "Evidência (2026-12-19) — amostra insuficiente
(registro histórico)" acima permanece sem alteração; o registro `N=0` de
2026-12-19 (consulta somente JSONL) não é apagado nem reescrito.

### Investigação (2026-12-22) — semântica das flags e correlação segura (AUR-114)

Investigação somente leitura sobre a telemetria AUR-108; nenhuma otimização,
cache, coleta nova, consulta nova ao NAS ou mudança de código foi realizada.

#### Semântica das flags no código

Mapeamento verificado em `internal/memorycontext/continuity.go` (base
v0.70.9/`9765f5e`):

| Flag | Código produtor | Semântica verificada |
|---|---|---|
| `outcome` | constantes linhas 21–23; default linha 96; atribuições linhas 101, 119, 125–130 | `confirmed`: janela com projeto correspondente, não truncada, com candidato de handoff na branch ativa antes do primeiro assistant/tool result (`evaluateHandoffWindow` com `found=true`, `err=nil`). `none`: sem projeto/arquivo resolvido (101), header de outro projeto (119) ou janela conclusiva sem evidência de handoff (130). `unknown`: valor inicial (96) e todos os caminhos com erro inconclusivo (125–126): falha de abertura, header/IO/JSON inválido, janela truncada ou ausência de evidência conclusiva de turno. |
| `truncated` | atribuição linha 113; detecção linhas 147–148 e 164–165 | Reflete `window.truncated`: `true` quando o total de bytes ultrapassa 1 MiB (`continuityScanMaxBytes`, 16) ou quando há um 65º registro não vazio antes de decodificar a próxima entrada (`continuityScanMaxEntries`, 17). `entries_read` fica limitado a 64; `bytes_read` pode incluir a linha que fez o total ultrapassar 1 MiB. Janela truncada gera erro em `evaluateHandoffWindow`, portanto `errors=1` e `outcome=unknown`. |
| `errors` | atribuições linhas 106, 115, 125 | `0` ou `1`: incrementa uma única vez na falha de `os.Open` (106), em erro de `readHandoffWindow` (115) ou em erro de `evaluateHandoffWindow` (125). Projeto não correspondente e ausência de evidência em janela conclusiva retornam `none` com `errors=0`. |

Campos complementares confirmados: `duration_ms` mede a chamada inteira via
`time.Since(started).Milliseconds()` no defer (linhas 92–95); `bytes_read` é a
soma dos bytes lidos na janela limitada e `entries_read` é
`len(window.entries)`. Não foi encontrada divergência semântica entre o código e
o contrato de `docs/OBSERVABILITY.md`; a única nuance registrada é
`bytes_read` poder superar 1 MiB pelo tamanho da linha que dispara
`truncated=true`, sem alterar o limite de leitura.

#### Sítio de emissão e parser

- `internal/telegram/continuity_notice.go`: `rememberContinuityBeforeTurn`
  só emite `slog.Info("continuity pre-turn scan", ...)` (linha 68) quando
  `continuityNoticeScope` (linhas 62, 136–150) resolve store de sessões,
  projeto e arquivo de sessão não vazio. Os campos emitidos são exatamente os
  seis do contrato — `duration_ms`, `bytes_read`, `entries_read`,
  `truncated`, `outcome`, `errors` — sem caminho, projeto, chat/user,
  sessão, prompt ou conteúdo de handoff. `hadEvidence` só é verdadeiro quando
  `err == nil && found`.
- `scripts/scan_window.py`: `SCAN_MSG="continuity pre-turn scan"`,
  `ALLOWED_OUTCOMES=("confirmed", "none", "unknown")` e `MIN_SAMPLES=100`;
  `parse_scan` exige os seis campos com tipos válidos (inclusive
  `errors in (0, 1)`), aplica a janela UTC half-open `[start, end)` pelo
  `time` do registro e descarta linhas malformadas ou ruído sem ecoar
  conteúdo; campos extras são descartados. `build_report` agrega somente
  contagens/totais e `nearest_rank_percentile` (1-based,
  `ceil(q * N)`); com `N < 100` (incluindo `N = 0`), `duration_ms_p50` e
  `duration_ms_p95` são `null` e `sample_status="amostra insuficiente"`.

#### Metodologia de correlação segura

- Permitido: apenas agregados numéricos e de estado — `window_start`,
  `window_end`, `scans`, `duration_ms_p50`/`duration_ms_p95` (somente com
  `N >= 100`; caso contrário `null`), `sample_status`,
  `bytes_read_total`, `entries_read_total`, `truncated`, contagens
  `confirmed`/`none`/`unknown` e `errors`.
- Proibido: logs crus, IDs de sessão/chat/usuário, caminhos, prompts, origem ou
  conteúdo de handoff, e qualquer correlação por evento ou identificador.
- Janela UTC half-open de 24–48 h com `N >= 100` para percentis; abaixo disso,
  declarar amostra insuficiente sem estimar valores. Janelas que atravessam
  releases não são comparadas para inferir regressão.

#### Evidência (2026-12-22) — janela da auditoria

Dados agregados já coletados na auditoria de 22/12/2026 (sem consulta nova ao
NAS):

- Janela UTC half-open: `[2026-12-20T12:00:00Z, 2026-12-22T12:00:00Z)`.
- `N=27`; `unknown=17`, `confirmed=10`, `none=0`; `truncated=17`;
  `errors=17`; `bytes_read_total=6818329`; `entries_read_total=1391`.
- `p50=null`, `p95=null`; `sample_status="amostra insuficiente"` (`N < 100`).
- Sem correlação por evento verificada; a coincidência numérica entre
  `unknown`, `truncated` e `errors` não foi tratada como correlação.
- A janela atravessa releases (incluindo v0.70.9), portanto não é usada para
  inferir regressão entre versões.

#### Conclusão (AUR-114)

**Sem evidência para otimizar.** A amostra é insuficiente (`N=27 < 100`), sem
percentis e sem custo mensurável que justifique mudança de comportamento; o
scan permanece sem cache, sem redução de leitura e sem coleta nova. Pendência:
aguardar janela futura válida com `N >= 100` e autorização específica antes de
qualquer proposta de otimização.

## Privacy & redaction

- All secrets (API keys, tokens, passwords) are redacted before storage
- Prompts are truncated to 500 bytes in `run_journal`
- Tool results are truncated to 1 KB in events
- Event metadata is limited to 4 KB
- Full prompt/checkpoint/tool output is never stored raw
- Debug output in Telegram is always redacted

## Data retention

Terminal runs older than `observability.retention_days` are pruned once at
startup and then daily while the daemon runs; running runs and runs inside the
retention window are preserved. When unset, `retention_days` defaults to 30
days (`runlog.DefaultRetentionDays`); explicit `0` disables automatic pruning.
Pruning removes terminal runs (`status != running`) and their events; events are
buffered and persisted in batch when a run completes (`Complete`/`RecordEvents`).
Manual pruning is available with `aurelia debug prune [--days N] [--dry-run]`
(omitting `--days` uses the configured/default window).
```
"observability": {
  "retention_days": 30
}
```

## Troubleshooting

**Q: Debug commands say "sem runlog"?**
A: Ensure the daemon has processed at least one message since the observability
upgrade was deployed. Old rows have empty extended fields.

**Q: Events show up but no provider/model info?**
A: Rows created before the observability migration have empty provider/model
fields. Run a new message to populate them.

**Q: `/debug errors` shows nothing but I know there were errors?**
A: The command shows the most recent runs across all chats. Use
`aurelia debug errors` from CLI to see global errors including from cron.
