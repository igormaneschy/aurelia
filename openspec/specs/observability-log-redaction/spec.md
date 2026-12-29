# observability-log-redaction Specification

## Purpose

Garantir que nenhum token de bot apareça em texto puro na saída de `initLogger`, em formato texto ou JSON, qualquer que seja o caminho pelo qual o valor chegou ao logger. Não cobre outras saídas de log, como `log.Printf` ou o sink de log do bridge.

## Requirements

### Requirement: The finished log line MUST NOT carry a bot token in plain text

Antes de chegar ao destino, cada linha de log produzida por `initLogger` MUST NOT conter token de bot no formato reconhecido por `internal/redact`, em nenhum campo: mensagem, valor, chave de atributo, nome de grupo, texto de erro, inclusive erro de `MarshalText` ou `MarshalJSON`. A linha MUST continuar válida quando o formato é JSON.

#### Scenario: Token in a slice, map, struct, pointer or byte slice

- **WHEN** um token sintético aparece dentro de um valor `slog.Any` de tipo não textual
- **THEN** a linha final, em texto e em JSON, não contém o token em texto puro

#### Scenario: Token after an escape in the line

- **WHEN** um byte de controle (ESC, BEL, backspace, tab, form feed ou quebra de linha) precede o token
- **THEN** a linha final não contém o token e mantém o escape escrito pelo handler

#### Scenario: Token in an attribute key, group name or marshal error

- **WHEN** o token aparece em uma chave de atributo, em um nome de grupo, em um atributo de `WithAttrs` ou no texto de um erro de `MarshalText`/`MarshalJSON` que falha
- **THEN** a linha final não contém o token em texto puro

#### Scenario: Two tokens and percent-encoded colon

- **WHEN** a linha contém dois tokens, ou um token com `%3A` no lugar de `:`
- **THEN** nenhum dos dois aparece em texto puro na linha final

### Requirement: Lines without a token MUST be written unchanged

A linha sem token MUST ser escrita com os mesmos bytes que o handler sem redação produziria.

#### Scenario: Ordinary lines keep their bytes

- **WHEN** uma linha sem token é escrita pelo escritor de redação
- **THEN** os bytes escritos são idênticos aos bytes produzidos pelo handler sem redação

### Requirement: Write errors MUST be propagated

O escritor de redação MUST devolver o erro do destino e zero bytes escritos.

#### Scenario: Failing destination

- **WHEN** o destino da linha devolve erro
- **THEN** o escritor devolve o erro e zero bytes

### Requirement: Panicking marshal methods keep slog's own output

Um MarshalJSON que entra em pânico MUST NOT derrubar o logger; a linha MUST manter o marcador do próprio slog e continuar JSON válido.

#### Scenario: Panicking MarshalJSON

- **WHEN** um `MarshalJSON` entra em pânico
- **THEN** o logger não entra em pânico, a linha mantém o marcador `!PANIC` escrito pelo próprio `slog`, e a linha continua JSON válido
