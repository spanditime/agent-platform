# Implementation changelog

Records completed work on this change. Planned work remains in `tasks.md`.

## 2026-12-15 — Worker UUID/token registration implementation

- Added migration `000006_worker_tokens`: unique `token_hash`, `created_at`, `activated_at`; carried existing active/paused `auth_hash` values into `token_hash`, cleared legacy `auth_hash`/`enrollment_hash` values and revoked legacy pending enrollment rows that had no pre-issued token.
- Replaced `POST /v1/workers/enroll` with pre-issued worker UUID/token creation and `POST /v1/workers/{id}/register` plus `GET /v1/workers/{id}/state`. Creation generates a UUID when omitted (or accepts a stable UUID) and returns `workerToken` once; only the SHA-256 hash is stored. Admin activate/pause/revoke/rotate transitions use the session/CSRF and recent-reauthentication model. Revocation clears token material atomically; rotation replaces it and invalidates the old token.
- Registration validates the supported capability shape and values, is idempotent, preserves administrator-controlled state, rejects malformed/unsupported capabilities without changing the stored record, and rejects wrong worker UUID/token pairings. Claims require active state; pending, paused and revoked workers cannot claim.
- Updated the worker to require `AP_WORKER_ID` UUID and a private `0600` `AP_WORKER_TOKEN_FILE` (plus the documented legacy `AP_WORKER_CREDENTIAL_FILE` read alias), never generate token material, register capabilities, poll state with bounded exponential backoff and jitter while pending or paused, preserve its token file, claim only after active, and stop on revocation or rejected credentials.
- Updated console markup/script for generated worker UUIDs, one-time token display and last-seen metadata; updated OpenAPI, architecture/domain/API/deployment docs, admin-console knowledge, operator walkthrough and Nix worker environment.
- Added PostgreSQL tests for creation/duplicate UUID/invalid token, activation/pause/revoke/rotation, unauthorized lifecycle calls, wrong UUID/token pairing, malformed/unsupported capabilities, idempotent registration, no pending claims, hash/plaintext redaction across API/session/audit responses and rotation/revocation invalidation. Added worker unit tests for pending, active, paused, revoked, unavailable-control-plane retries, bounded jitter and token-file validation.
- Updated worker, DeepSeek and Forgejo M1 fixtures to create pending workers, verify no claim before activation, activate and complete/attempt after activation, and scan logs/results for token leakage.

Validation actually run:
- `nix develop -c task validate:fast` passed (project contract, OpenSpec changes, JSON/OpenAPI contracts, repository hygiene, Go tests and `go vet`).
- `nix develop -c bash scripts/validate-migrations.sh` passed (19 tables).
- `nix develop -c task validate:postgres` passed (`scripts/test-local-startup.sh` and all `TestPostgres` tests).
- `nix develop -c bash scripts/test-worker-fixture.sh` passed (worker waited pending, was activated, captured project-flake 2.4.1 and baseline with expected mock inference failure; token not leaked).
- `nix develop -c bash scripts/test-deepseek-worker-fixture.sh` passed (pending wait/no pre-activation attempts, activation, completed attempt, commit and token redaction).
- `nix develop -c bash tests/fixtures/forgejo/m1-runner.sh` passed (pending worker registration/wait, activation, Git proxy grant, OpenCode edit, independent Actions status, human approval, observed merge; token not leaked).
- `bash -n` on modified fixture scripts and `git diff --check` passed.

Material limitations and follow-up:
- The legacy `auth_hash` and `enrollment_hash` columns remain nullable for forward migration compatibility but are unused and cleared by migration/revocation; no downgrade migration or old-pending-enrollment recovery path is provided beyond recreating those workers.
- The Nix worker module remains disabled for deployment; its token file must be provisioned privately by the operator.
- Human Git review of worker identity handling, independent validation and OpenSpec archive/spec sync remain required.

## 2026-12-16 — Archived after human Git merge

- Merged into `main` (PR #5) and synced worker-registration requirement changes into `openspec/specs/worker-registration/spec.md`. Archived as `openspec/changes/archive/2026-12-16-02-worker-token-registration/`.
