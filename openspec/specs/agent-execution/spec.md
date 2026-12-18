# agent-execution Specification

## Purpose

Define the worker-managed agent session and attempt loop: the worker controls the session, publishes the done work to the attempt's branch, verifies the repository stays clean, runs declared pre-commit validity checks, passes failures back to the agent, and bounds the fix loop.

## Requirements

### Requirement: REQ-EXE-001 Session control
The worker SHALL run the agent in a controlled session and own its lifecycle, including start, cancel, resume and terminate. The worker SHALL report session events and the session's final state. [Source: `docs/architecture/scheduling-and-workers.md`; newly proposed.]

#### Scenario: Cancellation
- **WHEN** an attempt is cancelled
- **THEN** the worker terminates the session and reports a cancelled result

#### Scenario: Resume
- **WHEN** a session resumes after an interruption
- **THEN** the worker restores the attempt context and continues rather than starting from scratch

### Requirement: REQ-EXE-002 Branch publication
The worker SHALL create or push the attempt's done work to the attempt's branch. The agent SHALL NOT hold stable-branch credentials or push to the stable branch itself. [Source: `docs/architecture/execution-and-integration.md`; newly proposed.]

#### Scenario: Worker publishes
- **WHEN** the attempt completes its work
- **THEN** the worker, not the agent, publishes the changes to the attempt's branch

#### Scenario: Agent cannot publish to stable
- **WHEN** the agent attempts to push to the stable branch
- **THEN** it has no credentials to do so and the attempt records the attempt

### Requirement: REQ-EXE-003 Clean-tree validation
The worker SHALL validate that the git tree is clean before publishing. A dirty tree or unexpected change outside the attempt scope SHALL stop the attempt and be reported. [Source: `docs/architecture/execution-and-integration.md`; newly proposed.]

#### Scenario: Clean tree
- **WHEN** the attempt leaves no uncommitted or out-of-scope changes
- **THEN** the worker publishes the attempt's branch

#### Scenario: Dirty tree
- **WHEN** the attempt leaves uncommitted changes or files outside its scope
- **THEN** the worker stops the attempt and records the unexpected changes

### Requirement: REQ-EXE-004 Pre-commit validity checks and fix loop
The repository SHALL declare a lightweight, separate pre-commit validity-check list (`validation.preCommit` / `before_scripts`) in `project.yaml`, distinct from the full `validation` map. The worker SHALL run it in-sandbox before publishing and SHALL NOT publish a failing revision. On failure, the worker SHALL pass the error back to the agent to fix in a new commit within the same session. [Source: `docs/product/project-contract.md`; newly proposed.]

#### Scenario: Checks pass
- **WHEN** the declared validity checks pass
- **THEN** the worker proceeds to publish

#### Scenario: Checks fail and agent fixes
- **WHEN** a validity check fails
- **THEN** the worker returns the error to the agent, which fixes it in a new commit and re-runs the checks

#### Scenario: No declared checks
- **WHEN** the repository declares no pre-commit checks and the execution profile requires them
- **THEN** the worker fails closed rather than publishing unvalidated work

### Requirement: REQ-EXE-005 Fix-attempt limits
The fix loop SHALL be bounded by a declared limit. When the limit is reached, the worker SHALL stop the attempt, report the last error, and leave the task unclaimed or failed for human attention rather than loop indefinitely. [Source: `docs/architecture/scheduling-and-workers.md`, retry policy; newly proposed.]

#### Scenario: Within limit
- **WHEN** the agent fixes the failure within the declared fix-attempt limit
- **THEN** the attempt proceeds to publish

#### Scenario: Limit reached
- **WHEN** the agent reaches the fix-attempt limit without a passing check
- **THEN** the attempt stops with the last error and no further automatic retry occurs
