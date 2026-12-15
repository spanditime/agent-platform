# Proposal

## Why

Worker enrollment currently needs both a worker ID and a separate enrollment token, and the worker exits when no credential is configured. That is more ceremony than the proven Actions-runner model: an administrator creates a runner, receives a UUID and token, and starts the runner with those values. The worker should be able to start, register, wait while it is inactive, and claim only after an administrator activates it.

## What Changes

- Replace the two-step enrollment credential with a pre-issued worker UUID and token, similar to Forgejo Actions runners. An administrator creates the worker in the console and receives the token once; the control plane stores only its hash.
- Let the worker start with the control-plane URL, worker UUID, token file and execution profile. It registers its capabilities, then waits with bounded backoff while the worker is pending or paused.
- Keep an explicit activation step: a created worker may start in `pending`, and the administrator activates it before claims are issued. The token is already scoped to that UUID, so no separate join secret or approval flow is required.
- Persist the worker token in a private file and reuse it across restarts. Rotation issues a new token once and invalidates the old token; revocation stops registration and claims.
- Keep the existing fenced claim, heartbeat and completion rules unchanged.
- Show worker state, capabilities, last-seen time and token rotation in the admin console.

This proposal is planning only. The current administrator-created worker and one-time enrollment credential are implemented; the UUID/token registration flow and wait-for-activation behavior are newly proposed.

## Capabilities

### Modified Capabilities

- `worker-registration`: registration now uses a pre-issued UUID and token, and a worker may wait while pending or paused.

## Impact

Affected areas are the agent-worker startup and retry loop, control-plane worker routes and storage, the admin console, PostgreSQL tests and operator documentation. Claim, lease and fencing policy remain unchanged. It requires human Git review because it changes worker identity handling. Source targets: `docs/architecture/scheduling-and-workers.md`, `docs/product/roadmap.yaml` M2, `docs/governance/policy.yaml` GOV-013, and the accepted `worker-registration` spec.
