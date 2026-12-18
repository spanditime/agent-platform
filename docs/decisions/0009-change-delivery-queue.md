# ADR 0009: Change delivery queue plan approval, concurrency, merge and blocker schema

Status: implemented in iteration `06a-change-delivery-queue`, archived as `openspec/changes/archive/2026-12-18-06a-change-delivery-queue/` (pending human Git review and merge). Date: 2026-12-16.

## Context

The platform needs to discover unfinished changes on a project's stable branch, index their tasks and blockers, queue eligible work, observe independent CI and human approval, merge or observe merge, then rescan and continue with the next eligible change. The proposal left the plan-approval marker, per-project concurrency policy, merge identity, task metadata and blocker schema open.

## Decision

- **Plan approval marker:** an active numbered change is approved only by an explicit `openspec/changes/<NN-kebab-case>/plan-approval.yaml` file committed on the reviewed stable branch. The document requires `apiVersion: platform/v1alpha1`, `kind: PlanApproval`, the exact change directory in `change`, a non-empty human `approvedBy` and an RFC3339 `approvedAt`. The queue never writes this file, and a complete artifact set without this marker is recorded as `plan-unapproved`. Archived changes are excluded from the active index; their identifiers count as delivered dependencies.
- **Task metadata and parsing:** `tasks.md` checkbox lines (`- [ ]` / `- [x]`) are parsed without executing repository code. Optional inline metadata uses `<!-- agent-platform-task: key=value; ... -->` with `id`, `dependsOn`, `conflictKeys`, `acceptance`/`acceptanceCriteria`, `workloadKind` (`planning`, `development`, `bugfix`), `role`, `secrets`/`requiredSecrets` and `protectedPaths`. Unknown keys are ignored for forward compatibility; malformed checkboxes, empty task text, duplicate task IDs, malformed metadata, invalid roles/secrets/workload kinds and protected-path declarations become `parse-error` or `policy-denied` blockers. Change-level `dependsOn` and `conflictKeys` use `<!-- agent-platform-change: ... -->` in `proposal.md`. Explicit `OPEN QUESTION:` lines in proposal, design, tasks or specs become `unresolved-question` blockers.
- **Concurrency policy:** a project's `project.yaml` `execution.maxParallelAgents` (default 1, bounded 1–32) caps active queued/running/review/approval jobs per project. Within that cap, independent changes may run concurrently, but only one active task per change is dispatched at a time; overlapping task/change conflict keys block the later item with a `conflict-key` blocker. Selection order is deterministic by change prefix (`NN`/`NNa`) then task order. A failed, stopped, awaiting-review, awaiting-approval or approved change stops new unrelated dispatch until the blocker is resolved by a human or rescan; failures are surfaced, not silently skipped.
- **Merge identity and human boundary:** publication, CI and review observation remain in the existing integration gate. An administrator submits human approval through `POST /v1/approvals` with `source=api-human`; workers, bots and the queue cannot create approvals. When the gate state is `approved` (exact reviewed head, independent CI success, Forgejo approval, recorded human approval and verified branch protection), an administrator may call `POST /v1/jobs/{id}/merge`; the control plane uses the configured service `AP_FORGEJO_AUTHORIZATION` identity with the exact `head_commit_id`. Otherwise merge is observed only through reconcile/webhook. A moved head, failed CI or rejected pull stops the change with `review-changes` or `validation-failed` blockers. Duplicate reconcile/webhook events and repeated merges are idempotent.
- **Blocker schema:** `project_blockers` stores stable key `kind|change|task|reason` inside a project, with a project-scoped deterministic ID, kind (`missing-artifact`, `plan-unapproved`, `unresolved-question`, `dependency-not-delivered`, `conflict-key`, `capability-unavailable`, `secret-unavailable`, `validation-failed`, `review-changes`, `policy-denied`, `parse-error`), reason, first/last seen, source revision, status and resolver/resolution fields. Repeated scans update `last_seen_at` without duplicates. Absent blockers close as `resolved by rescan`; human resolution records resolver, note and revision. Reappearing blockers on a new revision reopen the same stable row; resolution at the same revision stays resolved across duplicate rescans. `delivery_queue` and `project_changes`/`project_tasks`/`project_scans` are rebuildable projections keyed by project and exact source revision; old revisions are marked stale.
- **Visibility:** `GET /v1/projects/{id}/queue`, `/blockers` and the admin console show active changes, task checkboxes, readiness reasons, blockers, jobs/attempts, request state and the next eligible change/task without exposing secret values.

## Evidence

Disposable PostgreSQL integration tests in `cmd/control-plane/queue_integration_test.go` cover:

- complete, missing-artifact, plan-unapproved, unresolved-question, dependency-not-delivered, secret-unavailable, policy-denied, malformed and archived change fixtures;
- duplicate scans, source revision/stale projections, checkbox updates, blocker dedup/resolution/reopen, human resolution and incompatible-model capability blockers;
- deterministic dispatch of two independent changes, blocked dependent changes, conflict keys and failure stopping without skipping to an unrelated change;
- branch protection verification, refusal to merge before human approval and after approval invalidation, worker self-approval denial, queue-created definitions containing no protected-path authorizations;
- post-merge rescan and next-change continuation, duplicate reconcile/merge events, crash-equivalent external merge before DB commit, duplicate webhook delivery and admin console queue UI.

Unit tests in `internal/domain/changequeue` cover metadata parsing, nested lists, unknown metadata, malformed checkboxes and first-failure readiness ordering. Adapter tests in `internal/adapters/forgejo` cover Branch, Contents, FileContent and pinned MergePull behavior. `tests/fixtures/change-delivery-queue/queue-delivery.sh` runs these disposable checks.

## Consequences and limits

The plan-approval file is an explicit human Git action; existing active changes remain blocked until a human commits their approval marker. The first implementation reads stable branch contents through the Forgejo contents API at an exact commit; local bare Git or other forges are not yet adapters. Merge execution relies on the configured Forgejo service identity and branch protection; a real Forgejo runner/branch-protection fixture was not run in this environment and remains deployment verification. The admin console is server-rendered text/JSON views without live browser automation. Human Git review of this ADR, the readiness contract and the merge boundary remains required before merging the archived `06a-change-delivery-queue` implementation.

## Alternatives considered

- Approval encoded only in prose or inferred from a complete artifact set: rejected because prose is brittle and completeness is not human approval.
- One always-serial project with no conflict keys: rejected because independent changes and the existing concurrency setting should not block unnecessarily.
- Auto-merge after CI: rejected because human authorization is required.
- Let the queue approval path create approvals: rejected because automation must not self-approve.
