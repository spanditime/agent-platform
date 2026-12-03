# Spec Delta

## Purpose

Use read-only planning and review models to explore the project, review code and compare implementations with accepted specs, producing structured findings for humans instead of changing requirements or code.

## ADDED Requirements

### Requirement: REQ-PLN-001 Read-only planning and review roles
The platform SHALL define project-explorer, code-reviewer and spec-reviewer roles whose tool and write scopes are read-only. These roles SHALL require declared model capabilities and SHALL NOT modify code, accepted specs, roadmap or policy. [Source: `docs/product/governance.md`, planning and audit roles; `docs/architecture/execution-and-integration.md`; newly proposed.]

#### Scenario: Explorer attempts an edit
- **WHEN** a planning role attempts to modify a repository file
- **THEN** the attempt is blocked and the role returns a finding instead

#### Scenario: Model lacks a required capability
- **WHEN** a planning role maps to a model without the required planning or review capability
- **THEN** no runnable claim is issued and a task issue records the mismatch

### Requirement: REQ-PLN-002 Project exploration task
The control plane SHALL accept an on-demand exploration task that indexes the approved project revision, relevant specs, change proposals and architecture, and returns structured findings, open questions and proposed follow-up changes without editing files. [Source: user request for planning models that explore the project; newly proposed.]

#### Scenario: Explore a change area
- **WHEN** an exploration task names a change, capability or path
- **THEN** the planner returns findings tied to the approved revision and cites the source files it read

#### Scenario: Unbounded context
- **WHEN** the requested context exceeds the model's declared context capability
- **THEN** the task fails with a clear capability or budget error rather than truncating silently

### Requirement: REQ-PLN-003 Automated code review
The control plane SHALL support a code-review task that loads the change diff, task, accepted specs and review comments, and produces findings with severity, evidence and suggested remediation. It SHALL NOT approve or merge the change. [Source: user request for code reviews; `docs/governance/policy.yaml` GOV-004; newly proposed.]

#### Scenario: Review a change
- **WHEN** a code-review task runs on a request
- **THEN** it posts findings or a summary for humans and leaves approval unchanged

#### Scenario: Clean review
- **WHEN** no findings meet the configured severity threshold
- **THEN** the review records a clean result without implying human approval

### Requirement: REQ-PLN-004 Spec review and drift detection
The control plane SHALL support a spec-review task that compares an implementation or change with the accepted specs and reports missing requirements, contradictions, ambiguity or unimplemented claims. [Source: user request for spec reviews; `docs/governance/policy.yaml` GOV-009; newly proposed.]

#### Scenario: Implementation differs from spec
- **WHEN** the spec reviewer finds behavior not covered by the accepted requirement
- **THEN** it records a finding with the capability, requirement and evidence

#### Scenario: Conflicting specs
- **WHEN** two accepted requirements conflict
- **THEN** the reviewer reports the conflict and does not choose a winner silently

### Requirement: REQ-PLN-005 Findings persist as issues or comments
Planning and review findings SHALL be persisted as task/spec issues or request comments with stable IDs, severity, evidence and resolution state. A human SHALL resolve blocking findings. [Source: `docs/product/governance.md`, findings and remediation; newly proposed.]

#### Scenario: Finding becomes an issue
- **WHEN** a review produces a blocking finding
- **THEN** an open issue or review comment references the evidence and remains visible after restart

#### Scenario: Human resolves finding
- **WHEN** an authorized human resolves the finding
- **THEN** the issue records the resolver, resolution and revision

### Requirement: REQ-PLN-006 Budgets and model capability enforcement
Planning and review tasks SHALL use the project agent policy, model capability checks and configured budgets. They SHALL stop or escalate when a required capability or budget cannot be guaranteed. [Source: `docs/product/governance.md`, enforce budgets; newly proposed.]

#### Scenario: Budget exhausted
- **WHEN** a review task reaches its configured budget
- **THEN** it stops and reports partial findings rather than continuing unbounded

#### Scenario: Capability unavailable
- **WHEN** the selected model cannot satisfy the review role
- **THEN** no claim is issued and the task records an actionable issue
