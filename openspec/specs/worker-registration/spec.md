# worker-registration Specification

## Purpose

Worker registration gives the control plane an auditable identity and lifecycle for each agent worker before it can receive jobs or attempt credentials.

## Requirements

### Requirement: Administrator-created worker identity
The control plane SHALL require an authorized administrator to create a worker identity with a stable UUID and token before it can become active. The token SHALL be scoped to that UUID and disclosed only at creation or rotation. A worker SHALL NOT create or activate its own identity. [Source: `docs/architecture/scheduling-and-workers.md`; `docs/governance/policy.yaml` GOV-012/GOV-013; modified by `02-worker-token-registration`.]

#### Scenario: Create worker
- **WHEN** an administrator creates a worker identity
- **THEN** the control plane returns a UUID and one-time token and records the worker as pending

#### Scenario: Unauthorized worker creation
- **WHEN** a caller without administrator authority requests a worker identity or token
- **THEN** the control plane rejects the request without issuing a credential

#### Scenario: Worker activates itself
- **WHEN** a pending worker presents its valid UUID and token without administrator activation
- **THEN** the control plane registers its capabilities but issues no claim

### Requirement: Authenticated worker enrollment
A worker SHALL register using its UUID and token and SHALL report its runtime and isolation capabilities. Successful registration SHALL associate the token with that UUID. The worker SHALL NOT create or impersonate another identity or change administrator-controlled policy. [Source: `docs/architecture/scheduling-and-workers.md`; modified by `02-worker-token-registration`.]

#### Scenario: Valid enrollment
- **WHEN** a pending worker registers with its UUID, valid token and supported capabilities
- **THEN** the control plane records the capabilities and leaves the worker in its administrator-controlled state

#### Scenario: Unknown identity or credential
- **WHEN** registration uses an unknown UUID, invalid token, or another worker's token
- **THEN** the control plane rejects registration without changing worker state

#### Scenario: Reused enrollment credential
- **WHEN** a caller retries registration with a rotated or revoked token
- **THEN** the control plane rejects it without disclosing the current token

#### Scenario: Wrong worker identity
- **WHEN** a token is presented with a different worker UUID
- **THEN** the control plane rejects registration without changing either worker

#### Scenario: Unsupported capabilities
- **WHEN** a worker reports a capability set the platform does not support
- **THEN** registration fails with a clear capability error and no claims are issued

### Requirement: Worker lifecycle controls
An administrator SHALL be able to inspect, activate, pause, revoke and rotate a worker. A pending, paused or revoked worker SHALL receive no new claims; a revoked token SHALL fail authentication. [Source: `docs/architecture/scheduling-and-workers.md`; modified by `02-worker-token-registration`.]

#### Scenario: Pause worker
- **WHEN** an administrator pauses an active worker
- **THEN** that worker receives no new claims while its existing attempts remain subject to lease recovery

#### Scenario: Revoke worker
- **WHEN** an administrator revokes a worker
- **THEN** its token cannot register, claim, heartbeat or complete an attempt

#### Scenario: Rotate worker credential
- **WHEN** an administrator rotates a worker token
- **THEN** the old token stops authenticating and the replacement is shown once

### Requirement: Worker secret protection
Worker tokens SHALL remain outside managed repositories and SHALL be stored and logged only in non-recoverable form by the control plane. The worker SHALL store its token in a private file with restrictive permissions. [Source: `docs/governance/policy.yaml` GOV-013; modified by `02-worker-token-registration`.]

#### Scenario: Inspect worker
- **WHEN** an administrator retrieves a worker record
- **THEN** the response contains identity, state and capabilities without token material

#### Scenario: Worker logs
- **WHEN** the worker logs registration or claim activity
- **THEN** the token does not appear in the log

### Requirement: Per-worker request authorization
Claims, heartbeats, and completions SHALL be authenticated as a specific active worker. The control plane SHALL reject requests for another worker's identity or attempt. [Source: `docs/architecture/scheduling-and-workers.md`, fenced worker protocol.]

#### Scenario: Worker claims its own job
- **WHEN** an active worker authenticates and requests a claim for its identity
- **THEN** the control plane may issue an eligible claim using that worker's approved capabilities

#### Scenario: Cross-worker attempt update
- **WHEN** one worker reports a heartbeat or completion for another worker's attempt
- **THEN** the control plane rejects the update without changing the attempt

### Requirement: REQ-WRK-003 Pre-issued worker UUID and token
The control plane SHALL let an authorized administrator create a worker with a stable UUID and a one-time token, similar to an Actions-runner registration token. It SHALL store only the token hash and SHALL disclose the token only at creation or rotation. [Source: user request for UUID/token worker registration; `docs/architecture/scheduling-and-workers.md`; newly proposed.]

#### Scenario: Create a worker
- **WHEN** an administrator creates a worker in the console
- **THEN** the control plane returns the worker UUID and token once and records the worker in `pending` state

#### Scenario: Inspect a worker
- **WHEN** an administrator retrieves the worker later
- **THEN** the response shows UUID, state, capabilities and last-seen time without the token

### Requirement: REQ-WRK-004 Registration and waiting for activation
A worker SHALL start with the control-plane URL, worker UUID, private token file and execution profile. It SHALL register its capabilities and then wait with bounded backoff while it is pending or paused. It SHALL claim only after the worker is active. [Source: user request for a worker that waits until registered; `docs/architecture/scheduling-and-workers.md`; newly proposed.]

#### Scenario: Worker starts before activation
- **WHEN** a pending worker starts with a valid UUID and token
- **THEN** it registers its capabilities and waits without exiting or claiming a job

#### Scenario: Administrator activates the worker
- **WHEN** an administrator activates the pending worker
- **THEN** the worker observes the active state and begins claiming

#### Scenario: Control plane unavailable
- **WHEN** the control plane cannot be reached during registration or waiting
- **THEN** the worker retries with bounded backoff and preserves its token file

### Requirement: REQ-WRK-005 Token rotation, revocation and replay
The control plane SHALL support rotating and revoking a worker token. Rotation SHALL return the replacement exactly once and invalidate the old token. A revoked or rotated token SHALL fail registration and claims without changing another worker's state. [Source: `docs/architecture/scheduling-and-workers.md`; `docs/governance/policy.yaml` GOV-013; newly proposed.]

#### Scenario: Rotate token
- **WHEN** an administrator rotates a worker token
- **THEN** the old token stops authenticating and the replacement is shown once

#### Scenario: Revoke worker
- **WHEN** an administrator revokes a worker
- **THEN** its token cannot register, claim, heartbeat or complete an attempt

#### Scenario: Replayed credential
- **WHEN** a caller presents a previously rotated or revoked token
- **THEN** the control plane rejects it without disclosing the current token
