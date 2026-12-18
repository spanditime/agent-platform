# Tasks

## 1. Dependency DAG

- [ ] 1.1 Parse and persist task execution/integration dependencies from task metadata; build a per-project-revision DAG.
- [ ] 1.2 Reject cycles and missing references at scan/dispatch with a blocker or validation error; gate a dependent task on delivered dependencies.

## 2. Quotas

- [ ] 2.1 Define the quota schema (per-project and global: active attempts, per-window attempt budget, reserved validation/governance capacity) in the project contract and installation policy.
- [ ] 2.2 Enforce quotas at dispatch with deterministic fairness and release on terminal state; expose a clear exhaustion reason in the API/console.

## 3. Cancellation

- [ ] 3.1 Add an administrator cancel endpoint for jobs/attempts; propagate cancellation to the worker and terminate the sandbox within the bounded interval.
- [ ] 3.2 Verify fencing rejects stale completion after cancellation or lease expiry (regression test).

## 4. Retry and escalation

- [ ] 4.1 Distinguish transient vs permanent failures in attempt/result state and retry transient failures with bounded backoff.
- [ ] 4.2 Escalate permanent or limit-reached failures as blockers/issues; stop automatic redispatch (regression test for no infinite loop).

## 5. n8n feedback

- [ ] 5.1 Add an optional, credential-free n8n feedback adapter for progress, approvals, blockers and issues; keep it non-authoritative and best-effort.
- [ ] 5.2 Prove the core flow works with n8n absent (existing integration gates must still pass).

## 6. Verification and handoff

- [ ] 6.1 Add PostgreSQL/API tests for DAG cycle/missing-reference, quota exhaustion/release, cancellation + stale completion, transient retry and permanent escalation.
- [ ] 6.2 Run `task validate:fast`, `task validate:postgres` and the queue fixtures; update `changelog.md` with actual results and material limitations.
- [ ] 6.3 Update `docs/product/roadmap.yaml` (M2 `REQ-SCH-*`) and submit for human Git review.

## Workflow follow-up

- Obtain human Git review of the quota schema, cancellation surface and escalation boundaries before implementation.
- After implementation, independent validation and human review, sync accepted behavior and archive this change with its changelog.
