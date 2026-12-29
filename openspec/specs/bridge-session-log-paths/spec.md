# bridge-session-log-paths Specification

## Purpose

Garantir que linhas de log do bridge mostrem só o nome do arquivo de sessão, sem o diretório, inclusive em erros SDK brutos.

## Requirements

### Requirement: Session file paths MUST be logged as file names only

Linhas de log do bridge que contêm um caminho de arquivo de sessão MUST conter apenas o nome do arquivo, com a redação de segredos aplicada antes.

#### Scenario: Raw SDK error with a session path

- **WHEN** um erro SDK que contém um caminho `.jsonl` com diretório é registrado pelo sink de log do bridge
- **THEN** a linha contém o nome do arquivo e não contém o diretório

#### Scenario: Unmatched resume path

- **WHEN** um resume implícito não encontra o arquivo de sessão
- **THEN** a linha `session not found for resume=` contém apenas o nome do arquivo e o restante da linha permanece igual

#### Scenario: Keys glued to the path keep their label

- **WHEN** o caminho aparece como `resume=/dir/abc.jsonl`
- **THEN** a saída é `resume=abc.jsonl`

#### Scenario: Hostile long line

- **WHEN** uma linha de 1 MB com caminho de sessão no início é registrada
- **THEN** a mensagem registrada começa com o nome do arquivo, não contém o diretório e tem no máximo 2048 caracteres
