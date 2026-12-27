## ADDED Requirements

### Requirement: Summary reports coverage and fails closed on unreadable input
O sumário de auditoria SHALL informar os arquivos lidos, o período coberto, o número de linhas malformadas e o número de linhas legadas. Um arquivo ilegível SHALL produzir erro com código de saída diferente de zero e nenhum total parcial.

#### Scenario: Unreadable file
- **WHEN** um dos arquivos passados não pode ser lido
- **THEN** o sumário termina com erro e não imprime totais

#### Scenario: Single file with a rotated sibling
- **WHEN** apenas `audit-enforcement.log` é passado e existe `audit-enforcement.log.1` no mesmo diretório
- **THEN** o sumário imprime aviso de que a cobertura pode ser parcial

### Requirement: Legacy and incompatible records are counted separately
Registros sem `composition` SHALL ser contados no grupo `legacy`. Valores de `composition` fora do enum fixo, ou registros `enforced` ou `recorded` sem `rule` ou `tool_name`, SHALL ser contados como `incompatible` sem imprimir o valor original.

#### Scenario: Pre-composition record
- **WHEN** um registro `enforced` não contém `composition`
- **THEN** ele é contado no grupo `legacy` e não entra nos totais de composição

#### Scenario: Value outside the enum
- **WHEN** um registro traz `composition` fora do enum
- **THEN** o sumário mostra a contagem `incompatible` e não imprime o valor recebido

### Requirement: Program by composition aggregates use fixed values only
Os agregados por programa e composição SHALL usar somente nomes da lista fixa (ou `other`) e valores do enum. A saída SHALL NOT conter argumentos, texto de comando, nomes fora da lista ou contagens de argumentos.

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