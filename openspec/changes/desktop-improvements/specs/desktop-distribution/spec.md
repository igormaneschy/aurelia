## Purpose

Produz um bundle macOS assinado e, quando existirem credenciais, notarizado,
para que o app abra sem avisos de segurança e possa ser distribuído.

## ADDED Requirements

### Requirement: Signed build with local fallback

O build SHALL produzir um bundle assinado com Developer ID quando o certificado
estiver disponível e SHALL continuar a funcionar com assinatura ad-hoc/local
quando não estiver. O resultado SHALL indicar qual modo foi usado.

#### Scenario: Developer ID certificate is available

- **WHEN** o certificado Developer ID está no keychain
- **THEN** o bundle é assinado com esse certificado
- **AND** a verificação de assinatura passa

#### Scenario: No Developer ID certificate

- **WHEN** o certificado não está disponível
- **THEN** o build conclui com assinatura ad-hoc/local
- **AND** o resultado indica que o bundle não é distribuível

### Requirement: Notarization when credentials exist

Quando as credenciais de notarização estiverem configuradas, o build SHALL
submeter o bundle, aguardar sucesso e fazer staple. Uma falha SHALL ser
reportada com o motivo e o bundle não SHALL ser publicado.

#### Scenario: Successful notarization

- **WHEN** as credenciais estão configuradas e a submissão é aceite
- **THEN** o bundle é notarizado e o ticket é anexado
- **AND** o artefacto final abre sem o aviso de software não verificado

#### Scenario: Notarization failure

- **WHEN** a submissão é rejeitada
- **THEN** o build falha com o motivo devolvido pelo serviço
- **AND** não produz um artefacto marcado como notarizado

### Requirement: Credentials stay outside the repository

Credenciais SHALL vir do keychain ou do ambiente e SHALL NOT ser gravadas no
repositório nem nos artefactos. A ausência de credenciais SHALL produzir uma
mensagem accionável, não um erro genérico.

#### Scenario: Missing credentials

- **WHEN** o build de notarização corre sem credenciais
- **THEN** falha com uma mensagem que indica o que configurar
- **AND** não tenta publicar o bundle

#### Scenario: Secrets are not logged

- **WHEN** o build corre com credenciais
- **THEN** os logs não mostram passwords, chaves ou tokens
