# audit-enforcement-summary Specification

## Purpose
Resumir `scripts/audit-summary.sh` sobre `audit-enforcement.log` e suas rotações, mostrando cobertura, período, rotação, registros legados e incompatíveis, e falhar fechado (código 1, sem totais) quando uma entrada não pode ser lida. Os agregados não exibem comandos nem caminhos, e o contrato é verificado contra a saída do writer TypeScript real.

## Requirements

### Requirement: Summary reports coverage and fails closed on unreadable input
O sumário SHALL informar os arquivos lidos pelo nome-base, o período coberto, e os números de linhas malformadas, legadas, incompatíveis e truncadas. Um arquivo ausente, ilegível ou não regular, ou uma leitura que falhe no meio, SHALL produzir erro com código de saída diferente de zero e nenhum total.

#### Scenario: Unreadable file
- **WHEN** um dos arquivos passados não pode ser lido
- **THEN** o sumário termina com erro, código de saída 1 e não imprime totais

#### Scenario: Reader fails after emitting records
- **WHEN** a leitura falha depois de emitir registros
- **THEN** o sumário termina com erro, código de saída 1 e não imprime totais parciais

#### Scenario: Sort fails
- **WHEN** a ordenação dos registros falha
- **THEN** o sumário termina com erro, código de saída 1 e não imprime totais

### Requirement: Rotated siblings produce a coverage warning
Quando apenas um arquivo é passado, o sumário SHALL imprimir aviso de cobertura parcial se houver uma cópia rotacionada irmã não passada, ou se o arquivo passado for uma cópia rotacionada cujo arquivo atual não foi passado.

#### Scenario: Single file with a rotated sibling
- **WHEN** apenas `audit-enforcement.log` é passado e existe `audit-enforcement.log.1` no mesmo diretório
- **THEN** o sumário imprime aviso de que a cobertura pode ser parcial

#### Scenario: Rotated copy passed without its current file
- **WHEN** apenas `audit-enforcement.log.1` é passado
- **THEN** o sumário imprime aviso de que o arquivo atual está ausente

### Requirement: Legacy records are bash or Bash records without composition
Registros `enforced` ou `recorded` cujo nome de ferramenta é `bash` ou `Bash` e que não têm `composition` SHALL ser contados como `legacy` e permanecer nos totais. O writer grava `composition` somente para `"bash"`; a causa é um writer anterior ao campo ou uma chamada nomeada `Bash`.

#### Scenario: Pre-composition Bash record
- **WHEN** um registro `enforced` de `bash` não contém `composition`
- **THEN** ele é contado como `legacy` e permanece nos totais

#### Scenario: Bash-named call
- **WHEN** o writer registra uma chamada nomeada `Bash`
- **THEN** o registro é contado como `legacy` e permanece nos totais

#### Scenario: Non-Bash record without composition
- **WHEN** um registro `recorded` de `read` não contém `composition`
- **THEN** ele não é contado como `legacy`

### Requirement: Incompatible records are counted once
Um registro incompatível SHALL ser contado uma única vez como `incompatible`, sem imprimir o valor original do campo com defeito.

#### Scenario: Record with two defects
- **WHEN** um registro `enforced` tem `timestamp` malformado e não tem `rule`
- **THEN** o sumário conta esse registro uma única vez como `incompatible`

### Requirement: Defective block records stay in the section totals
Um registro `enforced` ou `recorded` com defeito de `timestamp`, `rule`, `tool_name` ou `composition` SHALL permanecer nos totais da seção e nas linhas de regra, ferramenta e programa, com `(none)` ou `other` quando for o caso. SHALL ficar fora das linhas de composição quando `composition` estiver fora do enum.

#### Scenario: Block with a bad composition value
- **WHEN** um registro `enforced` traz `composition` fora do enum
- **THEN** ele continua no total de bloqueios e na linha da sua regra e ferramenta, fica fora das linhas de composição, e é contado como `incompatible` sem imprimir o valor

#### Scenario: Block with a bad timestamp or no rule
- **WHEN** um registro `enforced` tem `timestamp` malformado, ou não tem `rule`
- **THEN** ele continua no total de bloqueios (a regra aparece como `(none)` quando ausente) e é contado como `incompatible`

### Requirement: Unknown enforcement is left out of every section
Um registro cujo `enforcement` tem valor diferente de `enforced` ou `recorded` SHALL NOT entrar em nenhuma seção, e SHALL ser contado como `incompatible`. Um registro sem a chave `enforcement` é uma chamada permitida e é lido normalmente.

#### Scenario: Unknown enforcement value
- **WHEN** um registro traz `enforcement` com valor diferente de `enforced` ou `recorded`
- **THEN** ele é contado como `incompatible`, fica fora de todas as seções e não tem o valor impresso

#### Scenario: Allowed call without enforcement
- **WHEN** um registro não tem a chave `enforcement`
- **THEN** ele é lido normalmente e não é contado como incompatível

### Requirement: Period covers every record read
O período SHALL cobrir todo registro lido com timestamp válido, inclusive os que não entram em seção.

#### Scenario: Unknown enforcement inside the period
- **WHEN** um registro com enforcement desconhecido tem o timestamp mais antigo
- **THEN** o período começa nesse timestamp

### Requirement: Printed names come from fixed lists
O sumário SHALL imprimir nomes de regra, ferramenta e programa somente quando estiverem nas listas fixas do writer. Nomes fora da lista SHALL aparecer como `other`; ferramentas `memory_*` aparecem como `memory_*`.

#### Scenario: Tampered tool name
- **WHEN** um registro traz `tool_name` ou `rule` com texto fora da lista
- **THEN** o sumário imprime `other` no lugar do texto recebido

#### Scenario: Writer adds a program name
- **WHEN** o writer passa a registrar um programa que não está na lista do script
- **THEN** o teste de contrato falha até que as duas listas concordem

### Requirement: File names cannot forge output lines
Os nomes de arquivo impressos SHALL ter caracteres de controle trocados por `?`, e SHALL ser passados ao awk por ambiente, não por atribuição `-v`.

#### Scenario: Name with a backslash and a newline
- **WHEN** um arquivo tem barra invertida e quebra de linha no nome e o conteúdo é um log válido
- **THEN** a saída tem uma única linha `Read:`, nenhuma linha forjada, e os totais são os do conteúdo

### Requirement: Aggregates and output contain no raw command text
Os agregados por programa e composição SHALL usar somente nomes da lista fixa (ou `other`) e valores do enum. A saída SHALL NOT conter argumentos, texto de comando, caminhos ou contagens de argumentos.

#### Scenario: Secret in a logged command
- **WHEN** o writer real registra um comando com segredo sintético
- **THEN** o segredo não aparece em nenhuma linha da saída do sumário

### Requirement: Summary is verified against the real writer output
O sumário SHALL ser verificado por teste que executa o writer real com entradas sintéticas, passa os arquivos gerados ao script e compara as contagens com o esperado. Uma mudança nas chaves registradas SHALL fazer esse teste falhar.

#### Scenario: Writer output produces the expected counts
- **WHEN** o teste grava com o writer real e executa o script sobre os arquivos gerados
- **THEN** as contagens por regra, ferramenta, programa e composição batem com os valores esperados

#### Scenario: Format drift fails the contract test
- **WHEN** o writer deixa de registrar uma chave obrigatória
- **THEN** o teste de contrato falha

### Requirement: The shell suite runs under npm test
O teste de shell SHALL rodar dentro de `npm test` em `bridge/`, sob `sh` e sob `/bin/dash` quando existir, sem depender do diretório atual.

#### Scenario: npm test runs the shell suite
- **WHEN** `npm test` roda em `bridge/`
- **THEN** o teste de contrato executa `scripts/audit-summary_test.sh` e falha se ele falhar
