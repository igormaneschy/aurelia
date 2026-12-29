## Purpose

Garantir que segredos de bot passados por `slog.Any` com tipos que não são texto não apareçam em nenhum formato do handler (texto ou JSON), sem alterar valores que não contêm segredo.

## ADDED Requirements

### Requirement: slog.Any values MUST be redacted when they carry a bot token

Quando um valor passado por `slog.Any` contém um token de bot no formato reconhecido por `internal/redact`, a saída do handler MUST NOT conter nenhuma cópia desse token nem a sua codificação base64, qualquer que seja o tipo dinâmico do valor e o formato (texto ou JSON).

#### Scenario: Token inside a slice, map, struct or byte slice is redacted

- **WHEN** um token de bot sintético aparece dentro de um valor `slog.Any` cujo tipo dinâmico não é string, error nem `fmt.Stringer`
- **THEN** a saída do handler, em formato texto e em formato JSON, não contém o token sintético

#### Scenario: Token reached only through a marshaler or a nested pointer

- **WHEN** o token aparece apenas em `MarshalText`, em `MarshalJSON` ou em um ponteiro aninhado
- **THEN** a saída não contém o token sintético em nenhum formato

#### Scenario: Token after a newline inside a nested string

- **WHEN** um token sintético segue uma quebra de linha dentro de um `[]string`
- **THEN** a saída do formato JSON não contém o token sintético

#### Scenario: Plain errors and text output are not marshalled

- **WHEN** um erro comum com campo exportado cujo `MarshalJSON` registra chamadas é registrado em formato texto ou JSON
- **THEN** o `MarshalJSON` não é chamado pelo wrapper, e em formato texto o wrapper não chama `json.Marshal`

#### Scenario: Methods that panic or nil values do not panic the logger

- **WHEN** um erro tipado nil, um `fmt.Stringer` nil, um `MarshalJSON` que entra em pânico ou um `MarshalText` que entra em pânico são registrados
- **THEN** o logger não entra em pânico e o valor é escrito como `<nil>` quando o método falha

#### Scenario: Values without a token keep their output

- **WHEN** um valor `slog.Any` sem token de bot é registrado
- **THEN** a saída é igual à saída do mesmo valor sem o handler de redação, em ambos os formatos

### Requirement: Existing redaction of errors and Stringers MUST be preserved

O tratamento atual de `error` e `fmt.Stringer` MUST continuar redigindo tokens de bot.

#### Scenario: Error and Stringer with a token stay redacted

- **WHEN** um `error` ou `fmt.Stringer` que produz um token de bot sintético é registrado
- **THEN** a saída não contém o token sintético
