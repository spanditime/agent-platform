# Proposal

## Why

The code factory needs a well-defined execution loop: the agent works in a session, and the worker — not the agent — publishes the done work, verifies the repository stays clean, runs the project's declared validity checks before committing, and hands a failure back to the agent to fix in a new commit, bounded by a fix-attempt limit. Today the worker protocol covers claim, heartbeat, cancellation and result capture, but not this session-to-publish loop with pre-commit validation and bounded retries.

## What Changes

- The worker SHALL run the agent in a controlled session and own its lifecycle (start, cancel, resume, terminate).
- The worker SHALL create or push the attempt's done work to the attempt's branch; the agent has no stable-branch credentials.
- The worker SHALL validate the git tree is clean before publishing; a dirty or unexpected tree SHALL stop the attempt and be reported.
- The repository SHALL declare a lightweight, separate pre-commit validity-check list (`validation.preCommit` / `before_scripts`) in `project.yaml`, distinct from the full `validation` map. The worker SHALL run these in-sandbox before publishing and SHALL NOT publish a failing revision.
- On a failed check, the worker SHALL pass the error back to the agent to fix in a new commit within the same session.
- The fix loop SHALL be bounded by a declared limit; when the limit is reached the attempt SHALL stop and report, never loop indefinitely.

## Capabilities

### New Capabilities

- `agent-execution`: the worker-managed agent session and attempt loop — session control, branch publication, clean-tree validation, pre-commit validity checks with a fix loop, and fix-attempt limits.

### Modified Capabilities

None. Existing claim, lease, isolation and integration behavior remain authoritative.

## Impact

Affected areas: the worker runtime adapter, the OpenCode adapter session control, `project.yaml` (declared validity checks and fix limits), and the scheduling documentation. It requires human review because it changes how the worker drives the agent and when work is published. Source targets: `docs/architecture/scheduling-and-workers.md`, `docs/architecture/execution-and-integration.md`, `docs/product/project-contract.md`, `docs/product/roadmap.yaml` M2.
