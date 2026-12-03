# Spec Delta

## Purpose

Turn explicit, authenticated request and issue comments into bounded automated work: explain a change, run a review, or produce a corrected revision with the new review context.

## ADDED Requirements

### Requirement: REQ-RVT-001 Authenticated comment ingestion
The control plane SHALL ingest authenticated Forgejo request and issue comment events through its signed inbox and SHALL recognize only explicit approved commands. It SHALL deduplicate by source event ID and SHALL NOT start work for an unknown, ambiguous or unauthorized comment. [Source: `docs/architecture/execution-and-integration.md`; accepted `integration-gates` requirements; newly proposed.]

#### Scenario: Valid command
- **WHEN** an authorized project member comments an approved command on a request
- **THEN** the control plane records the trigger once and starts the matching bounded task

#### Scenario: Duplicate webhook
- **WHEN** the same comment event is delivered twice
- **THEN** only one triggered run is created

#### Scenario: Unauthorized or unknown comment
- **WHEN** a comment has no recognized command or comes from an unauthorized actor
- **THEN** no task starts and the event is recorded without side effects

### Requirement: REQ-RVT-002 Bounded review context
A triggered task SHALL load the request or issue body, comments, current diff, accepted specs, linked change and prior attempt evidence into a bounded context. It SHALL fail with a clear budget or capability error rather than truncating silently. [Source: user request to load request/issue and comments into context; newly proposed.]

#### Scenario: Request context
- **WHEN** a trigger runs on a request
- **THEN** the context includes the request body, comments, diff, accepted specs and linked change within the configured budget

#### Scenario: Oversized context
- **WHEN** the context exceeds the model capability or budget
- **THEN** the run fails with an explicit incomplete-context error and no code changes

### Requirement: REQ-RVT-003 `/explain` command
The `/explain` command SHALL explain why the implementation or specification is the way it is, citing the relevant accepted requirement, change proposal and code paths. It SHALL NOT edit files, approve or merge. [Source: user request for `/explain`; newly proposed.]

#### Scenario: Explain implementation
- **WHEN** an authorized reviewer comments `/explain`
- **THEN** the platform posts an explanation that cites the requirement, change and code evidence

#### Scenario: Explain missing evidence
- **WHEN** the requested behavior is not described in the available specs or change
- **THEN** the explanation says so explicitly and does not invent a requirement

### Requirement: REQ-RVT-004 `/review` command
The `/review` command SHALL launch the configured code-review and spec-review roles on the current revision and post their findings or summary. It SHALL NOT approve or merge. [Source: user request for `/review`; newly proposed.]

#### Scenario: Review a request
- **WHEN** an authorized reviewer comments `/review`
- **THEN** the platform runs the configured review roles and posts findings for humans

#### Scenario: Review already running
- **WHEN** a review is already running for the same revision
- **THEN** the platform deduplicates or queues the request without launching an unbounded number of runs

### Requirement: REQ-RVT-005 Request Changes correction attempt
When a reviewer submits a `Request Changes` review, the control plane SHALL create a correction attempt for the same task with the new review comments in context. The correction attempt SHALL preserve the prior attempt evidence and SHALL require a new review for its resulting revision. [Source: user request to rerun the agent on Request Changes; `docs/architecture/execution-and-integration.md`; newly proposed.]

#### Scenario: Request Changes
- **WHEN** a human reviewer submits `Request Changes` on the current head
- **THEN** a correction attempt receives the review context and produces a new revision

#### Scenario: Prior approval
- **WHEN** a correction attempt publishes a new head
- **THEN** any approval for the old head is invalidated and a new review is required

### Requirement: REQ-RVT-006 Rebase policy for correction attempts
A correction attempt SHALL rebase or reconstruct onto the current stable or declared development base unless the task is explicitly marked speculative or discovery. Speculative and discovery tasks SHALL follow their pinned-base rules and SHALL NOT be silently rebased onto an unrelated base. [Source: user request to rebase on develop unless speculative/discovery; `docs/architecture/execution-and-integration.md`; M4 speculation requirements; newly proposed.]

#### Scenario: Normal correction
- **WHEN** a normal task receives a correction request and the base has moved
- **THEN** the attempt rebases or reconstructs onto the current approved base before validation

#### Scenario: Speculative or discovery task
- **WHEN** a speculative or discovery task receives a correction request
- **THEN** it keeps its pinned base and records why no rebase occurred

#### Scenario: Rebase conflict
- **WHEN** the correction cannot be rebased or reconstructed safely
- **THEN** the attempt stops with a conflict issue instead of overwriting human changes

### Requirement: REQ-RVT-007 Loop prevention and human authority
The platform SHALL ignore comments authored by the bot or by automated review output, SHALL rate-limit triggered runs, and SHALL NOT let a command supply human approval or merge authority. [Source: `docs/governance/policy.yaml` GOV-004/GOV-005/GOV-012; newly proposed.]

#### Scenario: Bot comment
- **WHEN** the project bot comments a command-shaped string
- **THEN** the platform does not start another run

#### Scenario: Command claims approval
- **WHEN** a comment or command asks the platform to approve or merge
- **THEN** the request is rejected and human review remains required
