# Design

## Context

This iteration is the first real self-managed delivery. It is not a product capability and has no spec delta. It validates the enablers and the change-delivery queue against this repository.

## Dependencies

Start only after these are implemented and reviewed:

- `01-admin-console` for first-boot administration and setup;
- `02-worker-token-registration` for a worker UUID/token and wait-for-activation flow;
- the Docker Sandboxes execution profile (re-planned by `10-code-factory-operating-model`) for isolation;
- `04-project-agent-policy` for `.agent-platform/agents.yml`, capabilities and protected paths;
- `05-project-bot-credentials` for the project bot that creates requests, pushes and comments;
- `06-secret-broker` only if the selected change needs external-service test credentials;
- `06a-change-delivery-queue` for stable-branch discovery, task/blocker indexing and continuation;
- `06d-side-by-side-sbx-deployment-test` for verified side-by-side sandbox creation and minimal test deployment;
- `06e-sbx-in-sbx-test-deployment` for the sandbox-in-sandbox Forgejo/runner/worker/simple-repo deployment validation;
- `06f-project-sbx-cli-manual-sessions` for the operator manual sandbox CLI and persisted manual agent sessions.

If a required dependency is incomplete, stop at the readiness check and record the missing enabler.

## Run plan

1. Complete first boot and the admin console sequence on a clean database with distinct credentials.
2. Register this repository at the exact stable commit with `.agent-platform/agents.yml`, roles, model capabilities and the confined worker profile.
3. Create a worker UUID/token, start the worker, activate it and confirm it claims only after activation.
4. Create a project bot identity/API key and confirm it can create requests, push and comment but cannot approve or merge.
5. Let the queue scan `main`, list active changes, tasks and blockers, and show why the selected change is eligible or blocked.
6. Confirm the plan is human-approved and no blocker applies; let the queue create the job.
7. Observe claim, pinned model/role/isolation revisions, confined execution, changed-path guard, commit and branch push.
8. Publish the exact head, observe independent CI, record human review for that head, and reconcile to an observed or authorized merge.
9. Confirm the queue rescans, marks the task delivered and selects the next eligible change or stops with a reason.
10. Capture redacted evidence and update the walkthrough.

## Stop conditions

- Queue cannot discover the selected active change.
- Plan is not approved or required artifacts are missing.
- A blocker or conflict key prevents readiness.
- The model lacks the role capability.
- Confinement cannot be established.
- CI is missing or fails.
- Human approval is missing or the head moves.
- A protected path would be modified.

## Evidence

Record project/source revision, change ID, task ID, job, worker, attempt/fencing token, role, model/capability revision, isolation profile/policy, pushed head, PR, CI, review, merge and the next queue decision. Do not include tokens, keys or authorization headers.

## Open research

- Which real change is the first target. The human sponsor selects it after the enablers land.
- Whether the first run uses a live external provider or a local compatible endpoint.
- Whether the queue runs one change at a time or independent changes concurrently for this repository.

## Alternatives considered

- Keep using the disposable fixture: rejected because it does not test the real manifest, roles, specs or queue.
- Let the agent choose its own first change: rejected because scope selection requires human authority.
- Treat dogfooding as a product capability: rejected because it adds no behavior; it is a validation run.
