# Tasks

## 1. Worker identity and token storage

- [x] 1.1 Replace the enrollment-credential flow with a pre-issued worker UUID and token. Store only a token hash and support pending, active, paused and revoked states. Add a forward-compatible migration and PostgreSQL tests for creation, duplicate UUID and invalid token; update `docs/architecture/domain-and-persistence.md` and `changelog.md`.
- [x] 1.2 Add administrator create, activate, pause, revoke and rotate operations. Return a token only at creation and rotation. Add tests for unauthorized operations, wrong UUID/token pairing and rotation/revocation invalidation.
- [x] 1.3 Ensure token hashes and plaintext tokens never appear in logs, API reads or audit records. Add a redaction test.

## 2. Worker registration and waiting

- [x] 2.1 Change worker startup to use UUID and a private token file. Register capabilities, then poll worker state with bounded exponential backoff and jitter while pending or paused. Unit-test pending, active, paused, revoked and unavailable-control-plane states.
- [x] 2.2 Make registration idempotent and reject unsupported capabilities without changing active workers. Add tests for wrong worker UUID, malformed capabilities and repeated registration.
- [x] 2.3 Ensure the worker begins claiming only after active and stops on revocation. Add an end-to-end fixture where a worker starts pending, waits, is activated, claims one job and completes it.

## 3. Console and documentation

- [x] 3.1 Add worker creation, token-once display, activation, rotation and revocation to the admin console. Integrate with the session/CSRF model from `01-admin-console` and add HTTP-level tests.
- [x] 3.2 Update the operator walkthrough with the UUID/token flow, token-file setup, rotation and recovery. Record the removed join-secret/approval path and any transition behavior for existing enrollment data.

## 4. Verification and handoff

- [x] 4.1 Run `task validate:fast`, `task validate:postgres` and the worker fixture; update `changelog.md` with actual results and material limitations.
- [x] 4.2 Confirm no claim is issued before activation and no token appears in workspace, logs or results.

## Workflow follow-up

- Obtain human Git review of the UUID/token trust model and activation semantics before implementation.
- After implementation, independent validation and human review, sync accepted behavior and archive this change with its changelog.
