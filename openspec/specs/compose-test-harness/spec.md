# compose-test-harness Specification

## Purpose

Provide a complete, reproducible Docker Compose test stack with all platform services, a seeded managed test repository and integration probes that verify product boundaries without running an actual coding agent or live model.

## Requirements

### Requirement: REQ-TST-001 Complete Compose service stack
The repository SHALL provide a versioned Docker Compose test stack that defines PostgreSQL 17 with migrations, Forgejo, control plane, probe worker and mock inference services, plus profile-gated definitions for Forgejo Runner, Vault-compatible secret backend, n8n, agent-worker and environment-worker. All images and binaries SHALL be pinned and verified, and optional services SHALL NOT be required for core probes. [Source: user request for a complete Docker Compose testing stack with all services; `docs/architecture/components.md`; `docs/architecture/deployment-packaging.md`; newly proposed.]

#### Scenario: Core stack starts
- **WHEN** a developer starts the compose core profile on a clean checkout
- **THEN** PostgreSQL applies migrations, Forgejo and control plane become ready, and mock inference and probe worker are available without host-installed Go, Git, psql or Forgejo tools

#### Scenario: Optional services are absent
- **WHEN** the core probe suite runs with optional Vault, n8n, runner and agent profiles disabled
- **THEN** core probes still pass and report optional profiles as not run

### Requirement: REQ-TST-002 Seeded managed test repository
The compose stack SHALL deterministically seed a credential-free managed test repository in Forgejo containing a valid project manifest, role declarations, project agent policy, active human-approved numbered changes with task metadata, archived and blocked change fixtures, branch protection and probe scripts with fixed revisions. [Source: `docs/product/project-contract.md`; `docs/architecture/validation.md`; newly proposed.]

#### Scenario: Repository is seeded
- **WHEN** the seed step completes
- **THEN** Forgejo contains the fixture repository at a recorded revision with a non-admin service identity, reviewer identity, bot identity, branch protection and reproducible fixture changes

#### Scenario: Stack is recreated
- **WHEN** the compose stack is torn down and started again
- **THEN** the seed produces the same repository structure and revisions without leftover credentials or state

### Requirement: REQ-TST-003 Probe workers without agent or model execution
The integration probes SHALL exercise worker, Git, CI, review, approval, queue, bot and secret boundaries through protocol probes and deterministic fixtures. They SHALL NOT invoke OpenCode, a coding agent, a live model provider or external accounts, and SHALL NOT require or assert model-generated code. [Source: user request for integration tests without an actual agent running, just test probes; `docs/architecture/validation.md`; newly proposed.]

#### Scenario: Probe worker claims and completes
- **WHEN** a probe job is queued and the probe worker is activated
- **THEN** the probe registers, waits, claims, heartbeats, pushes through the attempt-scoped Git broker and completes a deterministic result without starting an agent

#### Scenario: Live provider unavailable
- **WHEN** the compose stack runs offline with no model credentials
- **THEN** probes still reach the same claim, publication, review, merge, queue and secret boundaries using the mock provider and test values

### Requirement: REQ-TST-004 End-to-end product boundary probes
The compose suite SHALL probe service health/readiness, migrations, admin bootstrap/session/CSRF, project and model setup, publication, independent CI observation, exact-head human approval and merge gates, change delivery scan/dispatch/continuation, blockers, project bot brokerage and secret local/Vault grant redemption and redaction. [Source: implemented capabilities in `openspec/specs/`; `docs/architecture/validation.md`; user request for integration tests; newly proposed.]

#### Scenario: Gate negative cases
- **WHEN** probes attempt merge without approval, with a moved head, failed CI, unverified branch protection or worker self-approval
- **THEN** each attempt is rejected and no approval or merge is recorded

#### Scenario: Queue continuation
- **WHEN** a probe-delivered change is merged and the stable branch advances
- **THEN** the queue rescans, records delivery once and dispatches the next eligible fixture change without duplicate jobs

### Requirement: REQ-TST-005 Isolation, determinism and cleanup
The compose harness SHALL use unique project names, loopback-safe ports, disposable networks/volumes, no host Docker socket in probes, bounded readiness timeouts, idempotent reruns and failure cleanup. It SHALL collect bounded sanitized logs on failure and remove containers/volumes on exit. [Source: `docs/governance/policy.yaml` GOV-013; `docs/architecture/validation.md`; newly proposed.]

#### Scenario: Failed probe cleanup
- **WHEN** a probe fails or times out
- **THEN** failure logs excluding secret values are retained and the compose stack, networks and volumes are removed

#### Scenario: Rerun
- **WHEN** the compose suite is run twice against the same checkout
- **THEN** both runs produce the same probe result set without port, volume or seed conflicts

### Requirement: REQ-TST-006 Compose validation entry point and evidence
The repository SHALL expose one documented entry point to start, probe and tear down the compose stack, report skipped optional profiles and missing host prerequisites explicitly, and record verified image pins, commands and results in knowledge documentation without marking unverified services as passing. [Source: user request for Docker Compose testing; `docs/architecture/validation.md`; newly proposed.]

#### Scenario: Docker unavailable
- **WHEN** the compose entry point runs where Docker Compose is unavailable
- **THEN** it reports the missing prerequisite clearly and does not report the compose suite as passed

#### Scenario: Validation evidence recorded
- **WHEN** the compose suite passes on a supported host
- **THEN** the implementation changelog and knowledge note record the command, verified versions, active profiles, probe results and material host limitations
