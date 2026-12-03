# worker-registration Specification

## Purpose

Worker registration gives the control plane an auditable identity and lifecycle for each agent worker before it can receive jobs or attempt credentials.

## Requirements

### Requirement: Administrator-created worker identity
The control plane SHALL require an authorized administrator to create a worker identity and enrollment credential before a worker can register. The credential SHALL be scoped to that identity and disclosed only at creation. [Source: `docs/architecture/scheduling-and-workers.md`, worker capabilities and control-plane claims; `docs/governance/policy.yaml`, GOV-013.]

#### Scenario: Create worker
- **WHEN** an administrator creates a worker identity
- **THEN** the control plane returns a one-time enrollment credential and records the worker as pending

#### Scenario: Unauthorized worker creation
- **WHEN** a caller without administrator authority requests a worker identity
- **THEN** the control plane rejects the request without issuing a credential

### Requirement: Authenticated worker enrollment
A worker SHALL register using its one-time enrollment credential and SHALL report its runtime and isolation capabilities. Successful registration SHALL return a distinct per-worker authentication credential. A worker SHALL NOT create or impersonate another identity or change administrator-controlled policy. [Source: `docs/architecture/scheduling-and-workers.md`, worker capability advertisement.]

#### Scenario: Valid enrollment
- **WHEN** a pending worker registers with its issued credential and valid capabilities
- **THEN** the control plane marks that identity active, records the advertised capabilities, invalidates the enrollment credential, and returns a per-worker authentication credential once

#### Scenario: Unknown identity or credential
- **WHEN** registration uses an unknown identity, invalid credential, or another worker's credential
- **THEN** the control plane rejects registration without changing worker state

#### Scenario: Reused enrollment credential
- **WHEN** a caller retries registration with an already consumed enrollment credential
- **THEN** the control plane rejects it without disclosing the worker authentication credential

### Requirement: Per-worker request authorization
Claims, heartbeats, and completions SHALL be authenticated as a specific active worker. The control plane SHALL reject requests for another worker's identity or attempt. [Source: `docs/architecture/scheduling-and-workers.md`, fenced worker protocol.]

#### Scenario: Worker claims its own job
- **WHEN** an active worker authenticates and requests a claim for its identity
- **THEN** the control plane may issue an eligible claim using that worker's approved capabilities

#### Scenario: Cross-worker attempt update
- **WHEN** one worker reports a heartbeat or completion for another worker's attempt
- **THEN** the control plane rejects the update without changing the attempt

### Requirement: Worker lifecycle controls
An administrator SHALL be able to inspect, pause, revoke, and rotate a worker's authentication credential. Paused or revoked workers SHALL receive no new claims; revoked credentials SHALL fail authentication. [Source: `docs/architecture/scheduling-and-workers.md`, worker allocation and recovery.]

#### Scenario: Pause worker
- **WHEN** an administrator pauses an active worker
- **THEN** that worker receives no new claims while its existing attempts remain subject to lease recovery

#### Scenario: Revoke worker
- **WHEN** an administrator revokes a worker credential
- **THEN** that credential cannot register, claim, heartbeat, or complete an attempt

#### Scenario: Rotate worker credential
- **WHEN** an administrator rotates a worker credential
- **THEN** the old credential stops authenticating and the replacement is shown once

### Requirement: Worker secret protection
Worker enrollment and authentication credentials SHALL remain outside managed repositories and SHALL be stored and logged only in non-recoverable form by the control plane. [Source: `docs/governance/policy.yaml`, GOV-013.]

#### Scenario: Inspect worker
- **WHEN** an administrator retrieves a worker record
- **THEN** the response contains identity, state, and capabilities without credential material
