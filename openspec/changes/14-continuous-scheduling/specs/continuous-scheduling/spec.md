# Spec Delta

## Purpose

Add the M2 continuous-scheduling primitives that follow the first dogfooded change: task dependency DAG with cycle/missing-reference rejection, per-project and global quotas, administrator cancellation, bounded retry with permanent-failure escalation, and optional non-authoritative n8n feedback.

## ADDED Requirements

### Requirement: REQ-SCH-001 Task dependency DAG
The scheduler SHALL evaluate task execution and integration dependencies as a directed graph, reject cycles and missing references at scan/dispatch time, and mark a task eligible only when all its dependencies are delivered. [Source: `docs/architecture/scheduling-and-workers.md`; newly proposed.]

#### Scenario: Cycle rejected
- **WHEN** a project revision declares a dependency cycle
- **THEN** the scheduler rejects the plan with a blocker or validation error and dispatches nothing from that cycle

#### Scenario: Dependent waits
- **WHEN** a task depends on an undelivered task
- **THEN** the dependent task is not dispatched and its blocker reason names the missing dependency

#### Scenario: Dependency delivered
- **WHEN** the dependency is delivered and the dependent is otherwise eligible
- **THEN** the dependent becomes eligible in deterministic order

### Requirement: REQ-SCH-002 Quotas
The scheduler SHALL enforce per-project and global concurrency and attempt/resource quotas, release a quota on a terminal state, and refuse or defer dispatch with a clear reason when a quota is exhausted. [Source: `docs/architecture/scheduling-and-workers.md`; newly proposed.]

#### Scenario: Quota exhausted
- **WHEN** a project's active-attempt quota is reached
- **THEN** no further attempt is dispatched for that project until a slot is released

#### Scenario: Quota released
- **WHEN** an attempt reaches a terminal state
- **THEN** its quota slot becomes available for the next eligible task

### Requirement: REQ-SCH-003 Administrator cancellation
An administrator SHALL be able to cancel a job or attempt; the worker SHALL terminate the sandbox within a bounded interval and the fencing token SHALL reject any stale completion after cancellation. [Source: `docs/architecture/scheduling-and-workers.md`; `docs/architecture/isolation-and-environments.md`; newly proposed.]

#### Scenario: Cancellation
- **WHEN** an administrator cancels a running attempt
- **THEN** the worker reports a cancelled result and the sandbox is removed within the bound

#### Scenario: Stale completion after cancellation
- **WHEN** a cancelled or lease-expired attempt later submits a completion
- **THEN** the control plane rejects it as stale and does not overwrite later state

### Requirement: REQ-SCH-004 Bounded retry and escalation
The scheduler SHALL retry transient failures with bounded backoff and SHALL escalate permanent or repeated failures as blockers/issues rather than retrying indefinitely. [Source: `docs/architecture/scheduling-and-workers.md`; `docs/governance/policy.yaml` GOV-013; newly proposed.]

#### Scenario: Transient retry
- **WHEN** an attempt fails with a transient cause
- **THEN** it is retried with bounded backoff and no more than the configured retry limit

#### Scenario: Permanent failure escalated
- **WHEN** an attempt fails with a permanent cause or reaches its retry limit
- **THEN** it is recorded as a blocker/issue and is not automatically re-dispatched

### Requirement: REQ-SCH-005 Optional n8n feedback
When n8n is configured, the control plane SHALL emit bounded, credential-free feedback events for progress, approval requests, blockers and issues; the core flow SHALL remain fully functional when n8n is unavailable, and n8n SHALL NOT determine eligibility, allocate workers, own approval state or drive the queue. [Source: `docs/architecture/components.md`; `docs/product/scope.md`; newly proposed.]

#### Scenario: n8n unavailable
- **WHEN** n8n is not configured or is down
- **THEN** scheduling and delivery continue unaffected and no feedback is required

#### Scenario: Feedback delivered
- **WHEN** a blocker is created while n8n is available
- **THEN** a credential-free feedback event is emitted without blocking the queue

### Requirement: REQ-SCH-006 Deterministic fairness
Selection among eligible tasks SHALL be deterministic with fairness across projects and SHALL reserve capacity for validation and governance work. [Source: `docs/architecture/scheduling-and-workers.md`; newly proposed.]

#### Scenario: Deterministic order
- **WHEN** multiple eligible tasks compete for capacity
- **THEN** the selected order is deterministic and no project starves another under the global quota
