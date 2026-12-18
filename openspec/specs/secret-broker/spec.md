# secret-broker Specification

## Purpose

Store project and environment secrets in the control plane, give test jobs short-lived scoped grants, and keep values out of repositories, agents, logs and durable results.

## Requirements

### Requirement: REQ-SEC-001 Project and environment secret definitions
The control plane SHALL let an authorized administrator define secrets scoped to a project and, optionally, an environment. Each secret SHALL have a stable name, version and metadata. Repository files and task definitions SHALL reference the secret by name and SHALL NOT contain its value. [Source: user request for a secret manager like GitLab runners; `docs/architecture/isolation-and-environments.md`; newly proposed.]

#### Scenario: Define a secret
- **WHEN** an administrator creates a secret for a project environment
- **THEN** the control plane stores the value encrypted and exposes only name, version, scope and metadata

#### Scenario: Reference from a task
- **WHEN** a task or test step names an approved secret reference
- **THEN** the platform resolves the reference at run time and does not copy the value into the task definition

#### Scenario: Unknown or disabled secret
- **WHEN** a task references a missing or disabled secret
- **THEN** the job fails with an actionable configuration error and no fallback value

### Requirement: REQ-SEC-002 Metadata-only secret reads
The control plane SHALL expose secret metadata to authorized administrators and SHALL NOT return plaintext values through list, detail or status responses. Plaintext SHALL be available only through an authorized runtime grant. [Source: `docs/governance/policy.yaml` GOV-013; newly proposed.]

#### Scenario: List secrets
- **WHEN** an administrator lists project secrets
- **THEN** the response contains names, versions and scopes without values

#### Scenario: Inspect a secret
- **WHEN** an administrator inspects a secret
- **THEN** the value is not returned, even to an administrator session

### Requirement: REQ-SEC-003 Short-lived scoped grants
The control plane SHALL issue a secret grant only to an authorized job or test step for a specific project, environment, secret version and expiry. The grant SHALL be auditable and SHALL NOT be reusable after expiry, revocation or job completion. [Source: user request for launching automated tests against external services; `docs/architecture/execution-and-integration.md`; newly proposed.]

#### Scenario: Valid grant
- **WHEN** an approved test step requests an allowed secret
- **THEN** the control plane returns a short-lived grant bound to that step and records the access

#### Scenario: Expired grant
- **WHEN** a grant is used after its expiry
- **THEN** the request is denied and the job records the failure

#### Scenario: Wrong project
- **WHEN** a job requests a secret from another project or environment
- **THEN** the control plane denies the request and records an audit event

### Requirement: REQ-SEC-004 Agent isolation from test secrets
A coding agent SHALL NOT receive project secrets by default. Secrets SHALL be available only to an approved test step and SHALL be excluded from agent prompts, workspace files, environment variables, process arguments, logs and durable attempt results unless that step explicitly requires them. [Source: user request that models not access credentials; `docs/governance/policy.yaml` GOV-013; newly proposed.]

#### Scenario: Coding attempt
- **WHEN** a coding role runs without an approved secret-using test step
- **THEN** no project secret is mounted, injected or returned to the agent

#### Scenario: Approved integration step
- **WHEN** an approved test step requires a secret
- **THEN** the grant is limited to that step and redacted from the agent transcript and result

#### Scenario: Secret appears in output
- **WHEN** a process prints a secret value
- **THEN** the platform's redaction prevents it from entering logs or durable results

### Requirement: REQ-SEC-005 Optional external backend and fail-closed behavior
The control plane SHALL support an optional approved external secret backend such as Vault or SOPS-encrypted files. If the configured backend is unavailable or cannot prove the requested version, the broker SHALL fail closed and SHALL NOT substitute an empty, fake or unapproved value. [Source: `docs/architecture/isolation-and-environments.md`; newly proposed.]

#### Scenario: External backend available
- **WHEN** the configured backend returns the approved secret version
- **THEN** the broker issues a scoped grant without exposing the backend credential to the job

#### Scenario: Backend unavailable
- **WHEN** the configured backend cannot be reached
- **THEN** the job fails before running the external test and records an actionable error

#### Scenario: Unapproved backend configuration
- **WHEN** an operator configures an unsupported backend
- **THEN** secret grants are unavailable rather than silently stored in plaintext

### Requirement: REQ-SEC-006 Rotation, revocation and audit
The control plane SHALL support rotating and revoking secrets and versions, SHALL stop issuing grants for revoked material immediately, and SHALL audit secret creation, rotation, revocation and grant use without recording values. [Source: `docs/governance/policy.yaml` GOV-013; newly proposed.]

#### Scenario: Revoke a version
- **WHEN** an administrator revokes a secret version
- **THEN** new grants for that version fail and existing grants expire at their bound time

#### Scenario: Audit a grant
- **WHEN** a job receives a secret grant
- **THEN** the audit record identifies project, job, secret name, version, requester and time without the value

### Requirement: REQ-SEC-007 Agent-runtime secrets
The control plane SHALL store agent-runtime secrets — API tokens, MCP tokens and provider credentials — referenced by name in the project agent policy. It SHALL deliver them to an approved agent attempt only as short-lived grants bound to the role's declared secret references, never as durable values in the repository, prompt, workspace, logs or results. [Source: `docs/product/governance.md`; `docs/architecture/isolation-and-environments.md`; newly proposed.]

#### Scenario: MCP token grant
- **WHEN** an approved attempt uses a role-declared MCP token
- **THEN** the platform delivers a short-lived grant and the token value never appears in the repository or agent transcript

#### Scenario: Repository never contains the token
- **WHEN** the repository declares an agent-runtime secret
- **THEN** it references the secret by name only and stores no value

#### Scenario: Revoked agent-runtime secret
- **WHEN** an agent-runtime secret is revoked
- **THEN** new grants fail immediately and in-flight grants expire at their bound time
