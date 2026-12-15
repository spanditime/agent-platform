# Spec Delta

## Purpose

Let agents and the web UI query resolved knowledge — find already-resolved issues and guidance without a human, and explore task and knowledge state — while never exposing secrets.

## ADDED Requirements

### Requirement: REQ-RET-001 Query interface
The retrieval interface SHALL let agents and the web UI query by entity type (spec, task, lesson, finding), by state (planned, stalled, in-progress), and by requirement ID, and SHALL return provenance with the source revision. [Source: `docs/product/scope.md`; `docs/product/governance.md`; newly proposed.]

#### Scenario: Query by requirement
- **WHEN** an agent queries a requirement ID
- **THEN** the interface returns the matching spec, tasks, and findings with their source revisions

#### Scenario: Query by state
- **WHEN** the web UI queries tasks in a given state
- **THEN** it receives the tasks with provenance, ready to render

### Requirement: REQ-RET-002 Agent guidance lookup
An agent SHALL be able to find already-resolved issues and approved lessons without a human, from the resolved knowledge, so it does not re-ask a question the specs already answer. [Source: `docs/decisions/0006-two-tier-question-escalation.md`; newly proposed.]

#### Scenario: Resolved issue found
- **WHEN** an agent raises an ambiguity already covered by a resolved lesson or accepted spec
- **THEN** retrieval returns the relevant resolved knowledge and no human escalation occurs

### Requirement: REQ-RET-003 Least privilege and secret redaction
Retrieval SHALL return only resolved knowledge and SHALL NEVER expose secrets, credentials or tokens referenced in the repository. [Source: `docs/governance/policy.yaml` GOV-013; `docs/architecture/isolation-and-environments.md`; newly proposed.]

#### Scenario: Secret reference
- **WHEN** a knowledge record references a secret by name
- **THEN** retrieval returns the name only, never the value

#### Scenario: No credential in logs
- **WHEN** retrieval is invoked
- **THEN** no credential or token appears in the response or its logs

### Requirement: REQ-RET-004 Task-state view
The web UI SHALL display tasks as planned, stalled or in-progress, derived from the roadmap, changes and changelogs, without a human assembling the view. [Source: `docs/product/vision.md`; newly proposed.]

#### Scenario: State derivation
- **WHEN** the web UI opens a project
- **THEN** tasks are shown with their derived state and the source evidence for that state

#### Scenario: Stale projection
- **WHEN** the projection is out of date with the stable branch
- **THEN** the web UI indicates the state is stale rather than presenting it as current
