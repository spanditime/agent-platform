# change-delivery-queue Specification

## Purpose

Discover unfinished approved changes on a project's stable branch, index their tasks and blockers, and continuously deliver eligible changes through agent execution, review and human-authorized merge.

## Requirements

### Requirement: REQ-QUE-001 Stable-branch change discovery
The control plane SHALL index a project from an exact stable-branch revision and discover active OpenSpec changes under the project's changes path, excluding archived changes. It SHALL NOT treat a proposed or unapproved change as implementable. [Source: user request to scan main for available changes; `docs/product/project-contract.md`; newly proposed.]

#### Scenario: Active change present
- **WHEN** the stable revision contains a numbered active change with a complete proposal, specs, design and tasks
- **THEN** the control plane records the change and its tasks for readiness evaluation

#### Scenario: Archived or inactive change
- **WHEN** a change is under the archive path or has no approved plan
- **THEN** it is not queued for implementation

#### Scenario: Stale index after branch movement
- **WHEN** the stable branch moves to a new revision
- **THEN** the index is reconciled to the new revision and stale projections are marked stale

### Requirement: REQ-QUE-002 Change, task and blocker projections
The control plane SHALL persist indexed changes, implementation tasks and blockers with their source revision, status, dependencies, conflict keys, acceptance criteria and readiness reasons. Git SHALL remain the authoritative source; the database SHALL be a rebuildable projection. [Source: user request for a task and blocker database; `docs/architecture/domain-and-persistence.md`; newly proposed.]

#### Scenario: Rebuild from Git
- **WHEN** the projection is deleted or a rescan is requested
- **THEN** the control plane rebuilds it from the recorded stable revision without changing repository files

#### Scenario: Task changes
- **WHEN** a task checkbox, dependency or acceptance criterion changes in Git
- **THEN** the next scan updates the projection and records the new revision

#### Scenario: Blocker recorded
- **WHEN** a change is missing an artifact, has unresolved questions, failed dependencies or no compatible model
- **THEN** the blocker is stored with the affected change or task and a reason

### Requirement: REQ-QUE-003 Readiness and eligibility
The control plane SHALL declare a change or task eligible only when its required artifacts exist, its plan is approved, work remains, dependencies are delivered, no unresolved blocker or conflict key applies, and the project agent policy can resolve a compatible role and model. [Source: `docs/product/project-contract.md`, task metadata; `docs/governance/policy.yaml` GOV-011; newly proposed.]

#### Scenario: Eligible change
- **WHEN** an approved change has remaining tasks and no blockers or conflicts
- **THEN** the queue may create a job for its next eligible task

#### Scenario: Missing plan
- **WHEN** an active change lacks specs, design or tasks
- **THEN** it is blocked and not scheduled

#### Scenario: Dependency not delivered
- **WHEN** a task depends on work that is not merged or verified
- **THEN** the task remains blocked with the dependency named

#### Scenario: Incompatible model
- **WHEN** the project policy cannot resolve a model with the required capability
- **THEN** no job is created and a capability blocker is recorded

### Requirement: REQ-QUE-004 Continuous delivery queue
The control plane SHALL create jobs for eligible tasks in deterministic order and SHALL continue after a successful merge by rescanning and selecting the next eligible task. It SHALL respect project concurrency, conflict keys and resource policy. [Source: user request to implement changes one after another; `docs/architecture/scheduling-and-workers.md`; newly proposed.]

#### Scenario: First change delivered
- **WHEN** the queue has one eligible change
- **THEN** the platform creates its job, runs the worker and publishes the request

#### Scenario: Merge observed
- **WHEN** the request is merged after required CI and human approval
- **THEN** the platform records delivery, rescans the stable branch and evaluates the next eligible change

#### Scenario: Another change is in progress
- **WHEN** an eligible change conflicts with an active job's conflict key or project concurrency limit
- **THEN** it waits and exposes the reason

#### Scenario: Failure
- **WHEN** an attempt fails or a blocker appears
- **THEN** the queue stops that change, records the blocker and does not silently skip to an unrelated change

### Requirement: REQ-QUE-005 Human approval and merge boundary
The queue SHALL require independent CI and human approval for the exact reviewed revision before merge. The platform MAY merge through an authorized merge identity only after that approval, or observe a human merge; it SHALL NOT self-approve, auto-merge without approval or bypass protected paths. [Source: `docs/product/scope.md`; `docs/governance/policy.yaml` GOV-004/GOV-005/GOV-012; accepted `integration-gates` requirements; newly proposed.]

#### Scenario: Approval missing
- **WHEN** CI passes but no human approval exists for the head
- **THEN** the queue does not merge and reports awaiting approval

#### Scenario: Head moves
- **WHEN** the reviewed head changes before merge
- **THEN** the approval is invalidated and the queue waits for a new review

#### Scenario: Authorized merge
- **WHEN** human approval and required CI exist for the exact head
- **THEN** the platform may merge through its authorized identity or observe the human merge

### Requirement: REQ-QUE-006 Blocker lifecycle and rescan
The control plane SHALL record, deduplicate and resolve blockers as the source revision changes. A blocker SHALL keep its affected change or task out of the queue until a human or approved change resolves it. [Source: user request for blocker tracking; `docs/product/governance.md`; newly proposed.]

#### Scenario: Blocker resolved in Git
- **WHEN** a rescan finds that a missing artifact or dependency is now present
- **THEN** the blocker is closed and readiness is re-evaluated

#### Scenario: Repeated blocker
- **WHEN** the same blocker is observed on repeated scans
- **THEN** it is deduplicated and its observation time is updated

#### Scenario: Human resolution
- **WHEN** a human resolves a question or approves the change
- **THEN** the blocker records the resolver and the next scan may unblock the task

### Requirement: REQ-QUE-007 Idempotency and recovery
The queue SHALL deduplicate scans, jobs and external actions by source revision, change, task and event ID. After a control-plane restart, it SHALL reconcile in-flight jobs, leases and requests before creating duplicates. [Source: `docs/architecture/scheduling-and-workers.md`; accepted `integration-gates` requirements; newly proposed.]

#### Scenario: Duplicate scan
- **WHEN** the same stable revision is scanned twice
- **THEN** it produces one set of projections and no duplicate jobs

#### Scenario: Crash between merge and record
- **WHEN** the control plane restarts after an external merge but before recording it
- **THEN** reconciliation observes the merge and records delivery once

#### Scenario: Duplicate webhook
- **WHEN** the same merge or review event is delivered twice
- **THEN** it produces one effective transition

### Requirement: REQ-QUE-008 Queue visibility
The admin console SHALL show active changes, readiness, blockers, current attempts, pending approvals and the next eligible change. It SHALL explain why a change is not running without exposing secrets. [Source: user request for a proper UI; newly proposed.]

#### Scenario: Blocked change
- **WHEN** an operator views a blocked change
- **THEN** the console shows the blocker reason and affected task or artifact

#### Scenario: Queue progress
- **WHEN** a change is running or awaiting review
- **THEN** the console shows its job, attempt and request state with links to evidence
