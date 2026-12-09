## Purpose

Garante que imagens e documentos anexados no Desktop chegam ao daemon no NAS
como bytes, em vez de caminhos locais que o daemon não consegue ler.

## ADDED Requirements

### Requirement: Attachments travel as bytes

O cliente SHALL enviar o conteúdo do anexo, o nome original, o media type e a
categoria (imagem ou documento). O daemon SHALL validar quantidade, tamanho e
tipo antes de materializar o ficheiro.

#### Scenario: Image uploaded through the NAS

- **WHEN** o utilizador anexa uma imagem no Desktop em modo NAS
- **THEN** o cliente envia os bytes da imagem
- **AND** o daemon materializa o ficheiro e o pipeline recebe um caminho válido

#### Scenario: Document uploaded through the NAS

- **WHEN** o utilizador anexa um documento no Desktop em modo NAS
- **THEN** o cliente envia os bytes do documento
- **AND** o daemon copia o documento para o cwd do projeto antes do turno

#### Scenario: Invalid or oversized attachment is rejected

- **WHEN** o anexo excede o limite ou tem um tipo não suportado
- **THEN** o daemon rejeita o pedido com um erro accionável
- **AND** não deixa ficheiros temporários parciais

### Requirement: Attachment materialization is safe

O daemon SHALL escrever cada anexo num ficheiro temporário com nome gerado e
permissões restritas; o nome original SHALL ser usado apenas como metadado.
Caminhos relativos ou com traversal SHALL NOT influenciar o destino. Os
ficheiros temporários SHALL ser removidos no fim do turno, com sucesso ou erro.

#### Scenario: Malicious original name

- **WHEN** o nome original contém `../` ou caminhos absolutos
- **THEN** o ficheiro é criado com um nome gerado dentro do diretório temporário
- **AND** o nome original aparece apenas como metadado

#### Scenario: Cleanup after success or failure

- **WHEN** o turno termina ou falha
- **THEN** os ficheiros temporários do turno são removidos
- **AND** os documentos copiados para o cwd do projeto permanecem

### Requirement: Legacy path attachments remain compatible

O protocolo SHALL continuar a aceitar anexos por caminho para uso local/dev. Se o
caminho não existir no daemon, o erro SHALL explicar que o modo NAS exige upload
de bytes.

#### Scenario: Local development path is accepted

- **WHEN** o cliente e o daemon correm na mesma máquina e enviam um caminho válido
- **THEN** o anexo é processado como antes

#### Scenario: NAS path is not readable by the daemon

- **WHEN** um cliente antigo envia um caminho do Mac para o daemon no NAS
- **THEN** o daemon devolve um erro que distingue caminho inexistente de falta de permissão
- **AND** sugere o upload de bytes

### Requirement: Limits are consistent across the boundary

Os limites de quantidade e tamanho de imagens e anexos SHALL ser os mesmos no
cliente e no daemon, com erro accionável em ambos os lados.

#### Scenario: Client-side limit

- **WHEN** o utilizador tenta anexar mais ficheiros do que o limite
- **THEN** o cliente bloqueia o envio e indica o limite

#### Scenario: Daemon-side limit

- **WHEN** um cliente contorna o limite do cliente
- **THEN** o daemon rejeita o pedido com o mesmo limite e um erro claro
