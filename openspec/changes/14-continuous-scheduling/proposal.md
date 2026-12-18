# Proposal

## Why

`06a-change-delivery-queue` already delivers the discovery, blocker projection, conflict-key and continuation path for a single project under a concurrency cap. The M2 milestone also lists `dependency-DAG`, `quotas`, `cancellation`, `retry` and `n8n-feedback`, which close the gap between "deliver the first change" and "schedule independent and dependent tasks continuously with safe recovery". These follow the first dogfooded change rather than blocking it, but they are still M2 commitments with no implementation yet.

## What Changes

- Evaluate task execution and integration dependencies as a DAG with cycle and missing-reference rejection; dependents wait for delivered dependencies instead of failing or being skipped silently.
- Enforce per-project and global quotas (concurrency and attempt/resource bounds) with deterministic selection and quota release on completion.
- Allow an administrator to cancel a job/attempt; terminate the sandbox within a bounded interval and reject stale completion through the existing fencing token.
- Retry transient failures with bounded backoff and escalate permanent or repeated failures as blockers/issues; never loop indefinitely.
- Add an optional n8n feedback surface for progress, approvals and issues. n8n stays non-authoritative: the core flow keeps working when n8n is unavailable.

## Capabilities

### New Capabilities

- `continuous-scheduling`: dependency-DAG evaluation, quotas, cancellation, bounded retry/escalation and optional n8n feedback on top of the existing queue, lease and fencing primitives.

### Modified Capabilities

None. The existing change-delivery queue, claim, lease and integration behavior remain authoritative.

## Impact

Affected areas are the scheduler/queue dispatch, `task_definitions`/`jobs`/`attempts`/`leases` handling, project concurrency policy, the admin API/console, and the optional n8n integration. It requires human review because it changes scheduling and escalation behavior within protected M2 acceptance boundaries. Source targets: `docs/architecture/scheduling-and-workers.md`, `docs/architecture/execution-and-integration.md`, `docs/product/roadmap.yaml` M2, `docs/governance/policy.yaml` GOV-013/GOV-015.
