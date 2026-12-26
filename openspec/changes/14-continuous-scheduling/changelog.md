# Implementation changelog

Records completed work on this change. Planned work remains in `tasks.md`.

## 2026-12-26 — Continuous scheduling primitives

- Added migration `000012_continuous_scheduling` (40 application tables total): extended `project_blockers` kinds with `dependency-cycle`, `dependency-missing` and `permanent-failure`; added `scheduling_policies` (project/global quotas and retry policy), `jobs.attempt_count`/`retry_not_before`/`cancelled_at`/`cancel_reason` and `project_dispatch_state` for least-recently-dispatched fairness.
- Added `internal/domain/changequeue.ValidateDependencyGraph` with deterministic cycle detection (including change-level references that imply a change's tasks) and missing-reference rejection; wired into stable-branch scans so cycles/missing references become blockers and are never dispatched.
- Added quota enforcement (`quotaCapacity`) for per-project and global active-attempt quotas, per-window attempt budgets and reserved capacity, capping a single dispatch to remaining capacity and returning clear exhaustion reasons. Added global cross-project dispatch (`POST /v1/queue/dispatch`) with deterministic least-recently-dispatched fairness.
- Added administrator cancellation for jobs and attempts (`POST /v1/jobs/{id}/cancel`, `POST /v1/attempts/{id}/cancel`): marks the active attempt cancelled, removes the lease, stops the queue item and relies on the existing fencing/lease check to reject stale completions; workers observe cancellation on the next heartbeat and terminate the sandbox.
- Added bounded retry and escalation in `complete`: transient results (`retryable: true`, not permanent/policy-denied) return the job to `ready` with bounded exponential backoff up to `maxRetries`; exhausted or permanent failures open a `permanent-failure`/`validation-failed` blocker and stop redispatch (no retry loop). Worker now marks non-permanent infrastructure failures retryable.
- Added optional credential-free n8n feedback: events are recorded in `event_outbox` (`blocker.created`, `task.dispatched`, `attempt.retry`, `approval.requested`, `job.merged`, `job.cancelled`) and best-effort delivered to `AP_N8N_WEBHOOK_URL`; failures never affect scheduling and the core flow works when n8n is unset/down.
- Added admin scheduling policy endpoints (`GET/PUT /v1/projects/{id}/scheduling`, `GET/PUT /v1/scheduling/global`) with validation; added `continuous_scheduling_integration_test.go` covering DAG rejection, quotas/fairness/n8n, cancellation/stale fencing and retry escalation, and policy/cancel endpoint coverage.
- Updated migration table-count check in `scripts/validate-migrations.sh` to 40 tables.

Validation actually run on 2026-12-26:

- `go test ./...` — passed (unit tests including new `ValidateDependencyGraph` cases).
- `go vet ./cmd/... ./internal/...` — passed.
- `bash scripts/validate-migrations.sh` — passed (40 application tables).
- `bash scripts/test-postgres.sh` — passed all `TestPostgres*` tests including the four new continuous-scheduling tests; Postgres coverage gate passed (69.13% ≥ 68.33% baseline).
- `task validate:fast` — passed.

Material limitations:

- Dependency-DAG and quota semantics are covered by in-process/PostgreSQL tests; no live multi-worker/Forgejo end-to-end run was repeated for this iteration.
- Reserved capacity is modelled as capacity withheld from queue dispatch; no separate validation/governance queue yet exists to consume it.
- Global dispatch is an administrator-triggered endpoint; automatic continuous dispatch scheduling remains a worker/orchestration concern.
- Human Git review, spec sync into `openspec/specs/` and archival remain required before considering `14-continuous-scheduling` delivered.
