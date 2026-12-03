# Design

## Context

The current worker needs `AP_WORKER_ID` plus either `AP_WORKER_ENROLLMENT_TOKEN` or an existing credential file. The control plane creates a pending row with an enrollment hash, returns the enrollment token to the administrator, and exchanges it for a per-worker token. The worker exits when it has no token. This mirrors an earlier two-step design rather than the simpler runner model.

## Chosen model

Use a pre-issued worker UUID and token, similar to Forgejo Actions runners:

1. An administrator creates a worker in the console and receives the UUID and token once.
2. The control plane stores the UUID, a token hash, capabilities (initially empty) and state `pending`.
3. The worker is started with `AP_CONTROL_PLANE_URL`, `AP_WORKER_ID`, a private `AP_WORKER_TOKEN_FILE` and the execution profile.
4. The worker registers its capabilities and polls its state with bounded backoff.
5. An administrator activates the worker. Only then are claims issued.
6. The worker persists the token file and reuses it after restart.

This removes the separate enrollment secret, join request, installation join secret and approval channel. The token itself is the proof, and the administrator still controls activation.

## Trust boundary

- Creating or rotating a worker token requires an administrator session (or a scoped administrator API key once that exists).
- The token is a bearer credential for one worker UUID. It cannot create other workers, change policy or act as a human approver.
- The control plane stores only a hash. The token is shown once in the console and written to the worker's private file.
- A leaked worker token lets an attacker impersonate that worker, but not create identities, approve integration or read other workers' attempts. Rotation and revocation limit the window.
- Worker capabilities are validated on registration and cannot expand administrator-controlled policy.

## Data model

The `workers` table gains or formalizes:

- `id` as the stable UUID
- `token_hash`
- `state`: pending, active, paused, revoked
- `capabilities` as validated JSON
- `last_seen_at`, `created_at`, `activated_at`

No separate join-request table is needed. Pending workers are ordinary worker rows.

## Worker flow

1. Load URL, UUID, token file and execution profile.
2. If the token file is absent or unreadable, fail with a clear configuration error; do not generate a token.
3. Register capabilities.
4. Poll worker state with exponential backoff and jitter while pending or paused.
5. On active, begin the claim loop.
6. On revoked, stop and report the state.
7. On token rotation, the old token fails; the worker must be restarted with the new token file.

## Recovery

- If the worker crashes, the token file remains and registration is idempotent.
- If the control plane restarts, worker state is in PostgreSQL.
- If the token is lost, an administrator rotates it; the old token stops working.
- If the worker is paused, existing attempts remain subject to lease recovery and no new claims are issued.
- If a worker registers with unsupported capabilities, it stays pending or fails validation without affecting other workers.

## Open research

- Decide whether the worker should exit or keep polling after a revoked token. The recommendation is to exit so systemd restarts it with fresh configuration.
- Verify the console's one-time token display against the session/CSRF model in `01-admin-console`.
- Decide whether a worker may self-report a display name in addition to its UUID; the UUID remains authoritative.

## Alternatives considered

- Keep the two-step enrollment token: rejected as unnecessary ceremony once the administrator already controls activation.
- Unauthenticated join requests plus administrator approval: rejected because it adds a pending-request trust model without a security benefit over UUID/token.
- mTLS certificates: deferred until deployment packaging distributes certificates.
