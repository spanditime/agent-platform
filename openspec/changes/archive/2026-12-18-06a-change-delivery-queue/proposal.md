# Proposal

## Why

The platform cannot dogfood by itself because it has no product database of a project's active changes, tasks and blockers, and no contract that discovers unfinished work on the stable branch. A human must currently submit each bootstrap task by hand. To convert this repository into a project that the platform develops, the platform must scan `main`, see active OpenSpec changes that are not archived, persist their tasks and blockers, run eligible changes in order, publish requests, wait for human approval and merge, then rescan and continue.

## What Changes

- Add a project knowledge index built from an exact stable-branch revision. It reads `project.yaml`, `openspec/changes/NN-*` (excluding `archive/`), proposals, specs, designs, task checkboxes, acceptance criteria and declared dependencies.
- Persist change, task and blocker projections in PostgreSQL with source revision, status, dependencies, conflict keys and readiness reasons. The Git repository remains authoritative; the database is an index, not a replacement.
- Define the eligibility contract for an implementable change: required artifacts exist, plan is human-approved, tasks remain, dependencies are delivered, no unresolved blocker or conflict applies, and the project agent policy can supply a compatible role/model.
- Add a delivery queue that creates jobs for eligible tasks, schedules them through the existing claim/lease/fencing path, and publishes the resulting request. After independent CI and human approval for the exact head, the platform merges through an authorized merge identity or observes the human merge.
- On merge, webhook or periodic reconciliation, rescan the stable branch, update the index, invalidate stale projections, and continue with the next eligible change. Failed or blocked changes stop and surface why instead of being skipped silently.
- Record blockers such as missing proposal/specs/design/tasks, unchecked implementation tasks, unresolved questions, failed dependencies, unavailable model capability, missing secret or failing validation.
- Keep human approval and merge authority outside the agent. The queue cannot approve its own request or bypass CI, protected paths or policy.
- Show the queue, readiness, blockers, current attempt and next eligible change in the admin console.

This proposal is planning only. The current bootstrap submission, worker claim and integration gates are implemented; stable-branch change discovery, the task/blocker index and the continuous delivery queue are newly proposed.

## Capabilities

### New Capabilities

- `change-delivery-queue`: stable-branch change discovery, task/blocker projections, readiness, continuous delivery and post-merge continuation.

### Modified Capabilities

None. Existing project-registry, worker-management and integration-gates requirements remain authoritative; the queue composes them.

## Impact

Affected areas are project registration, Git import, PostgreSQL projections, task submission, scheduler, worker claims, Forgejo observation/merge, admin console and evidence. It requires human Git review because it lets repository content create scheduled work and introduces merge continuation. Source targets: `docs/product/roadmap.yaml` M2, `docs/product/project-contract.md`, `docs/architecture/scheduling-and-workers.md`, `docs/architecture/execution-and-integration.md`, and `docs/governance/policy.yaml` GOV-004/GOV-005/GOV-010/GOV-011.
