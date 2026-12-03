# Design

## Context

Project registration, bootstrap task submission, worker claims, PR publication, CI observation and merge reconciliation exist. They are driven by manually submitted tasks. OpenSpec holds active changes and tasks in Git, and `openspec/specs/` holds accepted behavior. There is no index of active changes, no task/blocker database and no loop that continues after a merge.

## Source of truth and projections

Git on the stable branch remains authoritative. The control plane builds a rebuildable projection:

- `project_changes`: change ID, numbered directory, source revision, plan status, blocker count, delivered status.
- `project_tasks`: task ID, change ID, checkbox state, dependencies, conflict keys, acceptance criteria, source revision.
- `project_blockers`: stable key, affected change/task, kind, reason, first/last seen, resolver.
- `delivery_queue`: eligible item, priority, state, job ID, request ID, reason waiting.

A scan reads the exact stable revision, parses `project.yaml`, the active change directories and their `proposal.md`, `specs/**/spec.md`, `design.md` and `tasks.md`, and upserts the projection. It does not write to the managed repository.

## Discovery and parsing

- Exclude `openspec/changes/archive/`.
- Require a numbered change directory and an approved plan artifact set.
- Parse task checkboxes `- [ ]` / `- [x]`, dependency notes and acceptance criteria.
- Read declared dependencies and conflict keys from task metadata or the change text.
- Treat missing plan artifacts, unchecked questions, unresolved blockers and unavailable capabilities as blockers.
- Record parse errors as blockers, not as empty successful scans.

## Readiness contract

An item is eligible when all hold:

1. The change is active and its plan is human-approved.
2. Unchecked implementation tasks remain.
3. Dependencies are delivered or merged.
4. No unresolved blocker or conflicting active job exists.
5. The project agent policy resolves a compatible role and model.
6. Required secrets or environments are available, or the task does not need them.

The queue records the first failed condition as the blocking reason.

## Delivery loop

1. Scan the stable revision and rebuild projections.
2. Select the next eligible task by deterministic priority, dependency order and conflict keys.
3. Create a job through the existing task/job path and schedule it.
4. Worker claims it, implements it and pushes the feature branch.
5. Control plane publishes the request, observes CI and awaits human approval.
6. After approval for the exact head, merge through the authorized merge identity or observe a human merge.
7. Reconcile the merge, mark the task delivered, rescan and continue.

The loop stops when no eligible task remains, a blocker needs a human, CI or review fails, or policy denies continuation.

## Human authority and merge

The queue is an automation of schedule and observation, not approval. It cannot create human approval, merge without approval, bypass protected paths or skip CI. Merge uses a restricted identity or observes the human action. A moved head invalidates approval and returns the item to review.

## Idempotency and recovery

- Scans key on project and stable revision.
- Jobs key on change, task and source revision.
- Webhooks key on source and event ID.
- A crash between merge and DB commit is resolved by external reconciliation before creating a new job.
- The projection can be deleted and rebuilt from Git without losing accepted behavior.

## Blocker model

Blocker kinds: `missing-artifact`, `plan-unapproved`, `unresolved-question`, `dependency-not-delivered`, `conflict-key`, `capability-unavailable`, `secret-unavailable`, `validation-failed`, `review-changes`, `policy-denied`, `parse-error`.

Blockers are deduplicated by a stable key derived from kind, change, task and reason. They close when a rescan or authorized human resolves them.

## UI

The admin console shows a queue board: active changes, readiness, blockers, current job/attempt, request/CI/review state and next eligible change. It explains why nothing is running.

## Open research

- Decide how a project declares “plan approved” in Git. Options: an approval record, a proposal status field, or the existence of a complete change plus a human approval event.
- Decide whether one change runs at a time per project or independent changes may run concurrently.
- Define task-to-dependency metadata precisely enough to parse without brittle prose.
- Verify Forgejo merge behavior through an authorized bot identity versus observing a human merge.
- Decide how `Request Changes` from `09-review-comment-triggers` interacts with the queue and approval invalidation.

## Alternatives considered

- Keep manual task submission: rejected because it cannot dogfood a repository continuously.
- Treat every active change as immediately executable: rejected because plans, dependencies and blockers are not always complete.
- Store task state only in PostgreSQL: rejected because Git is the authoritative project knowledge.
- Auto-merge after CI: rejected because human authorization is required.
