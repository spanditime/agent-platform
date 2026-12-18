# Proposal

## Why

Once the manual side-by-side sandbox works (`06d-side-by-side-sbx-deployment-test`), the platform still has to prove that an agent can operate inside the sandbox-in-sandbox deployment path: a dev sandbox forwarding to the host daemon, a sibling microVM running a worker attempt, and a small deployed Forgejo/runner/control-plane/worker stack with a simple test repository. Without this proof, the first dogfooded change would be the first time these pieces meet.

## What Changes

- Add a reproducible sandbox-in-sandbox test-deployment harness: inside the development sandbox, forward `SBX_DAEMON` to the host daemon, deploy PostgreSQL, control plane, Forgejo, Forgejo Actions runner and an agent worker, seed a small simple test repository, and register/activate the worker.
- Have an agent inside the sandbox execute and validate the deployment after `06d` has made side-by-side sandbox creation available: verify worker claim, confined sibling microVM launch, pinned runtime/model access, branch push, pull request, independent CI, human approval/reconcile and cleanup on the small test repository.
- Exercise Forgejo branch protection, signed webhook/CI observation, worker wait-for-activation, stale-token/fencing rejection and failure/cleanup paths in this deployment shape.
- Record all verified commands, versions, evidence, skipped prerequisites and discovered defects in `docs/knowledge/`; file missing product capabilities or spec issues instead of silently bypassing failed checks.
- Record an agent-friendly operator runbook for this deployment shape so later manual development and spec generation can reuse it.

This is a deployment validation and test-harness iteration. It declares `skip_specs: true` because it adds no product behavior requirement; if it discovers a product behavior gap, that gap becomes a recorded issue or separate proposed change.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

None.

## Impact

Affected areas are `sbx/` helpers, disposable deployment/test harness scripts and fixtures, `docs/knowledge/`, and the operator runbook. It depends on `06d-side-by-side-sbx-deployment-test` and precedes `07-dogfood-first-change` and `06f-project-sbx-cli-manual-sessions`. Human review is required for the deployment evidence and any proposed roadmap impact.
