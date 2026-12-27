## Purpose

Garantir que segredos de bot passados por `slog.Any` com tipos que não são texto não apareçam na saída do handler de redação, sem alterar valores que não contêm segredo.

## ADDED Requirements

### Requirement: slog.Any values MUST be redacted when they carry a bot token

Quando um valor passado por `slog.Any` contém um token de bot no formato reconhecido por `internal/redact`, a saída do handler MUST NOT conter nenhuma cópia desse token, qualquer que seja o tipo dinâmico do valor.

#### Scenario: Token inside a slice, map, struct or byte slice is redacted

- **WHEN** um token de bot sintético aparece dentro de um valor `slog.Any` cujo tipo dinâmico não é string, error nem `fmt.Stringer`
- **THEN** a saída do handler não contém o token sintético

#### Scenario: Values without a token keep their output

- **WHEN** um valor `slog.Any` sem token de bot é registrado
- **THEN** a saída é igual à saída do mesmo valor sem o handler de redação

### Requirement: Existing redaction of errors and Stringers MUST be preserved

O tratamento atual de `error` e `fmt.Stringer` MUST continuar redigindo tokens de bot.

#### Scenario: Error and Stringer with a token stay redacted

- **WHEN** um `error` ou `fmt.Stringer` que produz um token de bot sintético é registrado
- **THEN** a saída não contém o token sintético