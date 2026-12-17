# Design

## Context

The M2 queue (`06a-change-delivery-queue`) builds change/task/blocker projections, applies per-project `execution.maxParallelAgents` and conflict keys, and dispatches deterministically. This iteration adds the scheduling primitives that make continuous operation safe and recoverable: a task dependency DAG, quotas, cancellation, retry/escalation and optional n8n feedback.

## Dependency DAG

Task metadata declares execution and integration dependencies. The scheduler builds a DAG per project revision, detects cycles and missing references at scan/dispatch time and rejects an invalid graph with a blocker or validation error instead of dispatching an unsound plan. A dependent task is eligible only when every dependency is delivered (or archived as delivered), so a blocked dependent is surfaced, never silently skipped. Conflict keys remain a separate, narrower mechanism; the DAG handles ordering while conflict keys handle mutual exclusion.

## Quotas

- A project declares a concurrency cap (`execution.maxParallelAgents`, already enforced) and, optionally, attempt/resource quotas (active attempts, per-time-window attempt budget, reserved capacity for validation and governance).
- Global quotas bound total active attempts across projects. Selection is deterministic with fairness so no project starves another.
- A quota is released on terminal state (completed/failed/cancelled/merged). Exhaustion fails or defers dispatch with a clear reason rather than over-committing.

## Cancellation

- An administrator cancels a job or attempt through the admin API. The worker receives the cancellation on the next heartbeat/claim cycle, terminates the sandbox process tree within the bounded escalation interval (see `11-docker-sandbox-execution`), and reports a cancelled result.
- The existing fencing token rejects any stale completion after cancellation or lease expiry, so a cancelled attempt cannot overwrite later state.

## Retry and escalation

- Transient failures (network/timeout/lease expiry during claim) are retried with bounded exponential backoff and jitter, matching the worker's existing backoff.
- Permanent failures (policy denial, invalid graph, repeated check failure reaching the fix-attempt limit) are recorded as blockers/issues and stop automatic redispatch rather than looping.
- The distinction between transient and permanent is explicit in the result/attempt state so the scheduler never re-dispatches a permanent failure as a fresh attempt.

## n8n feedback

- n8n is an optional, non-authoritative notification layer. When configured, the control plane emits bounded, credential-free events for progress, approval requests, blockers and issues. n8n never determines eligibility, allocates workers, owns approval state or drives the queue.
- The core flow remains fully functional when n8n is absent; feedback is best-effort and is not a durability or correctness requirement.

## Recovery

Crash/restart recovery reuses the existing reconcile path: leases expire into recovery, attempts are reconciled, duplicate deliveries are idempotent, and quotas/conflicts are recomputed from persisted state.

## Open research

- Exact quota schema (per-project vs global, which resource dimensions) and where it lives in `project.yaml` or installation policy.
- Whether cancellation is exposed per-attempt, per-job or both, and the console surface.
- How n8n feedback is configured without leaking credentials and how delivery failures are reported.
