# Spec Delta

## Purpose

Give an operator a project-scoped CLI and server session API for manual development sandboxes that reproduce the worker's deployment shape and connections while remaining separate from automated attempts and integration authority.

## ADDED Requirements

### Requirement: REQ-CLI-001 Project-scoped manual development credential
The control plane SHALL let an authorized administrator create, rotate and revoke a manual-development API credential bound to exactly one project. The credential SHALL be shown once, stored only as a hash, audited, and SHALL NOT grant administrator, human approval, merge, branch-protection or cross-project authority. [Source: user request for separately configured manual-development API credentials; `docs/governance/policy.yaml` GOV-012/GOV-013; newly proposed.]

#### Scenario: Create manual development credential
- **WHEN** an administrator creates a manual-development credential for a project
- **THEN** the control plane returns the credential once and stores only its hash with project binding and audit metadata

#### Scenario: Rotate or revoke credential
- **WHEN** an administrator rotates or revokes the credential
- **THEN** the old credential stops authorizing manual sessions immediately and the operation is audited

#### Scenario: Cross-project or privileged use
- **WHEN** a manual-development credential is used for another project, administrator action, human approval, merge or branch-protection change
- **THEN** the control plane rejects the request without changing state

### Requirement: REQ-CLI-002 Interactive sandbox lifecycle
The CLI SHALL connect to the deployed control plane and create, list, inspect, resume, exec/attach to and terminate manual sandboxes for the credential's project using the project's declared sandbox profile. It SHALL fail closed when the sandbox backend, profile or required image is unavailable and SHALL clean up operator sandboxes on termination or failure. [Source: user request for a project sbx management CLI; `docs/architecture/isolation-and-environments.md`; newly proposed.]

#### Scenario: Create a manual sandbox
- **WHEN** an operator runs the CLI for an authorized project and exact revision
- **THEN** the CLI creates a sandbox matching the declared profile and records the manual session server-side

#### Scenario: Backend unavailable
- **WHEN** the sandbox backend or required image is unavailable
- **THEN** the CLI fails with an explicit capability error without running unconfined

#### Scenario: Terminate manual sandbox
- **WHEN** the operator terminates the manual session or creation fails
- **THEN** the CLI and control plane remove the sandbox within a bounded interval and report the cleanup result

### Requirement: REQ-CLI-003 Worker-parity profile with interactive mode
Manual sandboxes SHALL resolve the project's image, writable allowlist, read-only runtime, resource limits and egress inputs like worker attempts. Interactive mode MAY skip automated task-scope, protected-path and pre-commit checks but SHALL keep sandbox confinement and withhold stable-branch merge authority. [Source: user request; `docs/architecture/execution-and-integration.md`; `execution-isolation` REQ-ISO-001..007; newly proposed.]

#### Scenario: Profile parity
- **WHEN** an operator creates a manual sandbox from a project revision
- **THEN** its image, mounts, limits, read-only runtime and egress match the worker's resolved profile for that revision

#### Scenario: Interactive operator edits outside task scope
- **WHEN** the operator edits a path that an automated task would reject as protected or out of scope
- **THEN** the interactive sandbox permits the operator action within sandbox confinement while the manual session is recorded as non-task work

#### Scenario: Confinement still enforced
- **WHEN** the operator or agent attempts to write outside the sandbox allowlist or reach an unapproved destination
- **THEN** the sandbox denies the action and records the deviation

### Requirement: REQ-CLI-004 Connection selection and brokerage
An administrator SHALL configure whether a project's manual sessions reuse the project's worker inference/Git connections or use separately configured manual-development connections. The control plane SHALL broker short-lived scoped access for the session and SHALL NOT expose long-lived provider, Forgejo or database credentials to the CLI or sandbox. [Source: user request for same or separately configured connections; `project-bot-credentials`; `secret-broker`; newly proposed.]

#### Scenario: Reuse worker connections
- **WHEN** the administrator selects connection reuse for the project
- **THEN** the manual session obtains short-lived inference access through the same project connection path as worker attempts without receiving its credential

#### Scenario: Separate manual connections
- **WHEN** the administrator configures separate manual-development connections
- **THEN** the manual session uses those connections through short-lived grants without affecting worker connections

#### Scenario: Long-lived credential leakage
- **WHEN** a session response, CLI output, sandbox environment or audit record is inspected
- **THEN** long-lived provider, Forgejo or database credentials do not appear

### Requirement: REQ-CLI-005 Persisted manual agent sessions
The control plane SHALL persist manual agent sessions with stable ID, operator, project, revision, role/model, profile revision, sandbox identity, state transitions and redacted events/results, and support listing, inspection, resume and termination. Manual sessions SHALL remain separate from task attempts and SHALL NOT satisfy task completion, fencing or approval gates. [Source: user request for persisted agent sessions; `agent-execution`; newly proposed.]

#### Scenario: Session persists across CLI restart
- **WHEN** the CLI process exits or restarts and the operator resumes the same manual session ID
- **THEN** the control plane returns the persisted session metadata and state and the sandbox/session can be resumed if still valid

#### Scenario: Manual session cannot satisfy task gate
- **WHEN** a manual session reports activity or completion for a task or approval
- **THEN** the control plane records it as manual session evidence only and does not change task attempt, fencing or approval state

#### Scenario: Audit manual session
- **WHEN** an operator creates, resumes or terminates a manual session
- **THEN** the audit record identifies credential/project/operator/session/sandbox/time without exposing secret values

### Requirement: REQ-CLI-006 End-to-end agent validation
The CLI and control-plane manual-session API SHALL be exercised by an agent inside the sandbox-in-sandbox deployment from `06e-sbx-in-sbx-test-deployment`, including creating, persisting, resuming and terminating a manual session and verifying worker-parity confinement and connection brokerage. [Source: user request to test the CLI with an agent after sbx-in-sbx deployment is confirmed; `docs/governance/policy.yaml` GOV-004/GOV-013; newly proposed.]

#### Scenario: Agent validates CLI
- **WHEN** an agent inside the deployed sandbox runs the CLI with a manual-development credential
- **THEN** it creates, inspects, resumes and terminates a persisted manual session and the evidence records profile parity, grant use, redaction and cleanup
