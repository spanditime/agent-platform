# admin-console Specification

## Purpose

Give a new installation a safe first-boot administrator, session-based console access, one ordered setup sequence and project/model management without distributing a static administrator token.

## Requirements

### Requirement: REQ-ADM-001 First-boot administrator creation
When no administrator account exists, the control plane SHALL expose a first-boot setup flow that creates exactly one administrator. The flow SHALL be available only on a loopback listener or with a valid one-time bootstrap secret. After the first administrator is created, the setup flow SHALL be disabled. [Source: user request for admin creation on first boot instead of an admin token; `docs/architecture/api.md`; newly proposed.]

#### Scenario: Fresh installation on loopback
- **WHEN** no administrator exists and an operator opens the setup flow on the loopback listener
- **THEN** the control plane accepts the first administrator creation and then disables the setup flow

#### Scenario: Remote first boot without proof
- **WHEN** no administrator exists and a non-loopback caller attempts first-boot creation without the bootstrap secret
- **THEN** the control plane rejects the request and creates no administrator

#### Scenario: Second administrator through setup
- **WHEN** an administrator already exists and a caller attempts to use the first-boot flow
- **THEN** the control plane refuses and requires authenticated administrator action

### Requirement: REQ-ADM-002 Administrator authentication and sessions
The control plane SHALL authenticate administrators with a password hashed using an approved memory-hard function and SHALL issue a session cookie that is HTTP-only, SameSite-protected and Secure when served over TLS. State-changing console requests SHALL require CSRF protection. Sessions SHALL expire, be revocable, and require re-authentication for sensitive credential changes. [Source: user request for first admin setup and proper UI; `docs/governance/policy.yaml` GOV-013; newly proposed.]

#### Scenario: Successful sign-in
- **WHEN** an administrator presents valid credentials
- **THEN** the control plane creates a session and does not expose the password or session secret in URLs, logs or HTML

#### Scenario: Missing CSRF proof
- **WHEN** a state-changing request lacks a valid CSRF proof
- **THEN** the control plane rejects it without changing state

#### Scenario: Session revoked
- **WHEN** an administrator signs out or an administrator session is revoked
- **THEN** the old session can no longer perform administrative actions

### Requirement: REQ-ADM-003 Default administrator provisioning
The control plane SHALL support creating the first administrator from `AP_ADMIN_USER` and `AP_ADMIN_PASSWORD` on startup, similar to container database initialization. If the user is supplied without a password, the control plane SHALL generate a random password and print it once. It SHALL NOT overwrite an existing administrator or print the password on later starts. [Source: user request for default admin creation like PostgreSQL Docker; newly proposed.]

#### Scenario: Provision from environment
- **WHEN** no administrator exists and valid default administrator settings are present
- **THEN** the control plane creates the administrator and records that provisioning occurred

#### Scenario: Generated password
- **WHEN** a default administrator user is supplied without a password
- **THEN** the control plane generates a random password, prints it once to operator-only output, and stores only a hash

#### Scenario: Existing administrator
- **WHEN** default administrator settings are present but an administrator already exists
- **THEN** the control plane leaves the existing account unchanged and does not log a new password

### Requirement: REQ-ADM-004 Setup status and ordered first-run sequence
The control plane SHALL expose an authenticated setup-status view derived from actual configuration and storage. It SHALL report database readiness, credential-key availability, providers, models, project mappings, workers, Forgejo publication and webhook configuration. The console SHALL present one ordered sequence with prerequisites, verification results and the next eligible step. [Source: user request for a setup sequence; `docs/knowledge/m1-operator-walkthrough.md`; newly proposed.]

#### Scenario: Fresh installation
- **WHEN** an administrator opens the console on an empty installation
- **THEN** the console identifies the administrator, database and credential-key steps as required and later steps as blocked or not started

#### Scenario: Skip a prerequisite
- **WHEN** an administrator attempts a step whose prerequisite is incomplete
- **THEN** the console refuses the step and names the missing prerequisite

#### Scenario: Verify persisted state
- **WHEN** a step reports success
- **THEN** the console reads back the persisted state rather than trusting a client-side message

### Requirement: REQ-ADM-005 Project and model management console
The console SHALL let an authenticated administrator register and inspect projects, connect providers, register and update catalog models, set project workload mappings, create or inspect workers and view Forgejo readiness. It SHALL use the same domain rules and authorization as the API. [Source: user request for project/model management UI; accepted `model-catalog` requirements; newly proposed.]

#### Scenario: Register a project and mapping
- **WHEN** an administrator registers a project and maps `development` to an enabled model
- **THEN** the console shows the persisted project and mapping and later claims use that mapping

#### Scenario: Invalid mapping
- **WHEN** an administrator selects a disabled model or unknown workload kind
- **THEN** the console reports the validation error and does not persist the mapping

#### Scenario: Duplicate project
- **WHEN** an administrator registers an existing project ID
- **THEN** the console reports the conflict without overwriting the existing project

### Requirement: REQ-ADM-006 Distinct credential purposes and safe key lifecycle
The control plane SHALL keep authentication, encryption and provider credentials in distinct purposes and SHALL reject detectable reuse. The console SHALL generate an encryption key only when none is configured and SHALL accept an imported replacement only when it decrypts every stored connection. It SHALL NOT overwrite an existing private key file. [Source: user request to avoid conflicting keys; `docs/governance/policy.yaml` GOV-013; newly proposed.]

#### Scenario: Generate the first key
- **WHEN** no encryption key or encrypted connection exists
- **THEN** the console can generate a key in private control-plane state and returns only configured status

#### Scenario: Attempt to replace a working key
- **WHEN** an encryption key is already configured
- **THEN** the console refuses generation and requires an import that unlocks existing connections

#### Scenario: Credential purpose collision
- **WHEN** an administrator or API-key value equals another authentication token
- **THEN** the control plane rejects it where the values are available for comparison

### Requirement: REQ-ADM-007 Console secret handling
The console SHALL require administrator authentication for every status or mutation request. Passwords, session secrets, provider keys, encryption keys, worker credentials, Forgejo tokens and webhook secrets SHALL NOT appear in browser storage, cookies other than the session, URLs, logs or rendered HTML. [Source: user request for a proper UI; `docs/governance/policy.yaml` GOV-013; newly proposed.]

#### Scenario: Reload after sign-in
- **WHEN** the administrator reloads the console
- **THEN** the session is restored only through the protected cookie and no credential is read from local or session storage

#### Scenario: Status response
- **WHEN** the console requests setup or credential status
- **THEN** no secret value appears in the response
