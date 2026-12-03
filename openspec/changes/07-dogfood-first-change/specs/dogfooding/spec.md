# Spec Delta

## Purpose

Prove the platform against its own repository by delivering one real, human-approved change through the same API, worker, isolation, role and integration path intended for managed projects.

## ADDED Requirements

### Requirement: REQ-DOG-001 Self-registration as a managed project
The installation SHALL register this repository as a managed project at an exact stable revision, using its declared manifest, roles, OpenSpec knowledge paths and validation commands. The registration SHALL NOT copy project knowledge into platform-owned storage as a replacement for Git. [Source: `docs/product/project-contract.md`; `docs/product/governance.md` (platform registered as a project); newly proposed.]

#### Scenario: Register the repository
- **WHEN** an authorized administrator registers this repository at a stable commit
- **THEN** the control plane records the project and can resolve its manifest, roles, specs, changes and validation commands

#### Scenario: Stale or invalid manifest
- **WHEN** the manifest or role files at the selected revision are invalid
- **THEN** registration fails with an actionable issue and no jobs can be scheduled for that revision

### Requirement: REQ-DOG-002 Real delivery path
The first dogfooded change SHALL use the control plane, a self-registered worker, confined execution, role and model capability enforcement, the pinned OpenCode runtime, Forgejo publication, independent CI, human review for the exact head and an observed merge. It SHALL NOT use a fixture-side commit, direct completion substitution or auto-merge. [Source: `docs/architecture/execution-and-integration.md`; accepted `integration-gates` and `worker-management` requirements; newly proposed.]

#### Scenario: Worker produces the change
- **WHEN** the approved task is claimed
- **THEN** the worker produces the commit inside its confined workspace and pushes only the authorized feature branch through the attempt-scoped Git grant

#### Scenario: Missing enabler
- **WHEN** the setup console, worker self-registration, confinement or role/model enforcement is unavailable
- **THEN** the dogfooding change does not start and the missing enabler is reported as a blocker

#### Scenario: Review is not satisfied
- **WHEN** independent CI or human approval for the exact head is missing
- **THEN** the job remains undelivered

### Requirement: REQ-DOG-003 One real approved change
The dogfooded task SHALL correspond to one real change that a human selected and approved from the repository's backlog. The change SHALL be useful on its own and SHALL NOT be a fixture, a synthetic demonstration or an unreviewed rewrite of accepted requirements. [Source: user request for a real use case; `docs/product/roadmap.yaml` M2; newly proposed.]

#### Scenario: Human selects the change
- **WHEN** the operational enablers are accepted
- **THEN** a human selects and approves one bounded change and records its task/revision provenance

#### Scenario: Change is only a fixture
- **WHEN** the proposed dogfooding work would only exercise test scaffolding without delivering user-visible behavior
- **THEN** it is rejected as the first dogfooded change

### Requirement: REQ-DOG-004 Evidence and limitations
The run SHALL produce a redacted evidence record linking project/source revision, task revision, job, worker, attempt/fencing token, role, model and capability revision, isolation profile and policy revision, pushed head, PR, independent CI, reviewer approval and observed merge. It SHALL record skipped checks and material limitations. [Source: `docs/product/traceability.md`; accepted `integration-gates` requirements; newly proposed.]

#### Scenario: Evidence is complete
- **WHEN** the dogfooded change is delivered
- **THEN** an operator can trace the full path from approved revision to merge without secret material

#### Scenario: A step is skipped
- **WHEN** a live provider, production isolation or optional integration is not exercised
- **THEN** the evidence record names the skipped step and does not claim it as verified

### Requirement: REQ-DOG-005 Human control and stop conditions
The platform and agent SHALL NOT approve their own integration or merge. Human review SHALL remain mandatory for the exact reviewed revision. The run SHALL stop and report an issue rather than proceed when a protected requirement must change, the selected model lacks the role capability, confinement cannot be established, CI is missing or the branch moves after review. [Source: `docs/product/scope.md`; `docs/governance/policy.yaml` GOV-004/GOV-005/GOV-012; newly proposed.]

#### Scenario: Agent tries to approve itself
- **WHEN** the worker or the control plane's automated path attempts to supply human approval
- **THEN** the approval is rejected and the job remains undelivered

#### Scenario: Branch moves after review
- **WHEN** the reviewed head changes before merge
- **THEN** the platform invalidates the approval and requires review of the new head

#### Scenario: Protected requirement needs to change
- **WHEN** the dogfooded change discovers that an accepted requirement is wrong
- **THEN** the attempt stops with a spec issue and the requirement change follows a separate reviewed change
