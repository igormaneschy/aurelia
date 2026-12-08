## MODIFIED Requirements

### Requirement: Authorization is enforced at dispatch
The system SHALL check current grants and the complete effective tool capability set before dispatch. It SHALL fail closed when authorization cannot be verified, including on concurrent job modifications or revocation, and SHALL define the dispatch point after which in-flight execution cannot be recalled. It SHALL resolve job identifiers and owner-scoped mutations only within the authenticated owner's scope.

#### Scenario: Approval is revoked before dispatch
- **WHEN** a grant is revoked before the job is dispatched
- **THEN** the system SHALL NOT dispatch the job under that grant

#### Scenario: Agent or extension adds side-effecting tools
- **WHEN** the effective tool set contains side-effecting tools not included in the reviewed grant
- **THEN** the system SHALL block dispatch until the revised permissions are approved

#### Scenario: Job prefix belongs to another owner
- **WHEN** a caller resolves or mutates a job prefix that matches a job owned by another user
- **THEN** the operation SHALL NOT resolve or change that job

#### Scenario: Ambiguous prefix within the owner
- **WHEN** a prefix matches multiple jobs owned by the caller
- **THEN** the system SHALL reject the operation as ambiguous
