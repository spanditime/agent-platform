# Spec Delta

## Purpose

Let an administrator select provider, model and settings per agent role and per project with deterministic fallback, and resolve the effective model at claim time from the pinned role, so implementation, planning and review roles can use different models.

## ADDED Requirements

### Requirement: REQ-RTE-001 Per-role and per-project model selection
An administrator SHALL be able to assign a provider, model and optional settings to an agent role for a project through the web API/console, and SHALL be able to list and update those assignments. [Source: `docs/architecture/api.md`; newly proposed.]

#### Scenario: Assign a role model
- **WHEN** an administrator assigns a model to the `review` role for a project
- **THEN** the assignment is stored, listed and versioned, and later claims for that role resolve to that model

#### Scenario: Invalid assignment rejected
- **WHEN** an assignment names an unknown role or a disabled/missing model
- **THEN** the request is rejected with an actionable error and no partial assignment is stored

### Requirement: REQ-RTE-002 Deterministic fallback
Role-based resolution SHALL follow a deterministic precedence — role override, then workload-kind mapping, then project default — and SHALL record which level produced the effective model. [Source: `docs/architecture/scheduling-and-workers.md`; newly proposed.]

#### Scenario: Role override wins
- **WHEN** a role override exists for a task's role
- **THEN** the claim uses the role override rather than the workload-kind mapping

#### Scenario: Fallback to workload kind
- **WHEN** no role override exists
- **THEN** the claim falls back to the existing workload-kind mapping

### Requirement: REQ-RTE-003 Claim-time resolution and capability pin
At claim time the control plane SHALL resolve the effective model from the pinned role and routing revision, verify the model is enabled and satisfies the role's required capabilities, and pin the provider/model/capability/revision into the claim; a mismatch SHALL record a task issue rather than substitute a model. [Source: `openspec/specs/role-model-policy`; newly proposed.]

#### Scenario: Capability mismatch
- **WHEN** the resolved model lacks a required role capability
- **THEN** the claim is refused with a task issue and no attempt is created

#### Scenario: Revision pinned
- **WHEN** an attempt is claimed under a routing revision
- **THEN** later routing changes do not affect the in-flight attempt

### Requirement: REQ-RTE-004 Sealed credentials and audit
Routing management SHALL never expose provider API keys in responses or the console, and SHALL record an audit entry for each routing change. [Source: `docs/architecture/api.md`; `docs/governance/policy.yaml` GOV-013; newly proposed.]

#### Scenario: Key not exposed
- **WHEN** routing assignments are listed or the console is rendered
- **THEN** provider API key values are absent and only metadata/revisions are shown

#### Scenario: Audit recorded
- **WHEN** a routing assignment is created or updated
- **THEN** an audit entry records the actor, project, role, model and revision
