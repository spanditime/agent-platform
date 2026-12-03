# Design

## Context

The M1 fixture proved the API-to-PR path with a disposable repository and a loopback profile. This repository already contains the managed-project contract, role files, OpenSpec knowledge and Taskfile validation commands, but the platform has not consumed them as a real project. The first dogfooding run is the transition from fixture evidence to operational evidence.

## Dependencies

This change starts only after these are implemented and reviewed:

- `01-admin-console` for first-boot administration and a repeatable installation sequence;
- `02-worker-token-registration` for a worker UUID/token and wait-for-activation flow;
- `03-confined-agent-execution` for the isolation profile that makes untrusted project commands acceptable;
- `04-project-agent-policy` for the project agent policy, coding capabilities and protected-path stops;
- `05-project-bot-credentials` for the project bot that creates requests, pushes and comments under its own identity;
- `06-secret-broker` only if the selected change needs external-service test credentials.

If any required dependency is incomplete, the run stops at the setup check and records the missing enabler. It does not substitute the disposable fixture profile for a real one.

## Change selection

The human sponsor selects one bounded change from the M2 backlog after the enablers are accepted. Selection criteria:

- user-visible or operational value on its own;
- touches code, tests and possibly a change directory, but does not require editing accepted specs, roadmap or policy;
- fits one attempt and one PR;
- has deterministic fast validation and an independent CI check;
- has a clear rollback or can be abandoned without leaving the repository inconsistent.

A fixture-only change is not acceptable. If the selected change requires a protected requirement update, it is split: the requirement change goes through a separate human-reviewed change first, then the implementation task may proceed.

## Run plan

1. Apply migrations to a clean database and start the control plane with distinct admin, integration, encryption and Forgejo credentials.
2. Complete the setup console sequence and record the verified status of each step.
3. Register this repository at the exact stable commit with `.agent-platform/agents.yml`, the developer role, coding-capable model and confined worker profile.
4. Create a worker UUID/token, start the worker, activate it and confirm it claims only after activation.
5. Create a project bot identity/API key and confirm it can create requests, push and comment but cannot approve or merge.
6. Submit the human-approved task with the change ID, baseline commit, scope and acceptance criteria.
7. Observe claim, pinned model/role/isolation revisions, workspace creation, OpenCode execution, changed-path guard, commit and feature-branch push.
8. Publish the exact head, observe independent Actions, record human review for that head, and reconcile to an observed merge.
8. Capture redacted evidence and update the roadmap only from that evidence.

## Trust boundaries

- The human sponsor approves the change and the final merge. The platform records but cannot manufacture that approval.
- The developer role may write code, tests and the approved change directory. Accepted specs, roadmap, policy and role definitions are protected and produce a spec issue instead of a silent edit.
- The worker holds only its own credential and the attempt-scoped Git/inference grants. Long-lived provider and Forgejo credentials stay in the control plane.
- The confinement profile protects the host and other attempts. The control plane remains the only PostgreSQL client.

## Recovery and stop conditions

- If the worker or control plane restarts, leases and attempts reconcile; a stale completion is rejected.
- If the branch head moves after review, approval is invalidated and review is required again.
- If CI is missing or fails, the job remains undelivered.
- If a protected path changes, publication stops and a spec issue is opened.
- If the model lacks the coding capability, no claim is issued.
- If confinement cannot be established, the attempt fails before OpenCode starts.

## Evidence

Record the fields in the accepted integration-evidence format, plus role and capability revisions and the isolation profile/policy revision. Keep the record in `docs/knowledge/` and link it from the change `changelog.md` and the roadmap. Do not include tokens, keys or authorization headers.

## Open research

- Which exact change is the first real dogfood target. The sponsor selects it after the enablers land.
- Whether the first run uses a live external provider or a local compatible endpoint. The evidence must state which.
- Whether the native deployment profile is sufficiently isolated for this repository, or the run uses a tighter temporary profile. Production isolation remains separately reviewed.

## Alternatives considered

- Keep using the disposable fixture: rejected because it does not test the real manifest, roles, specs or validation commands.
- Start with a second managed project: rejected because it adds project onboarding before the platform proves its own contract.
- Let the agent choose its own first change: rejected because scope selection requires human authority.
