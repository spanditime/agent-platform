# Implementation changelog

Records completed work on this change. Planned work remains in `tasks.md`.

## 2026-12-15 — First unfinished iteration implementation

- Added migration `000005_admin_console`: `admin_users`, `admin_sessions`, `bootstrap_state` and `admin_audit`, with Argon2id password hashes, SHA-256 session/CSRF hashes, expiry/revocation and recent re-authentication timestamps.
- Added first-boot administrator creation with loopback default, one-time bootstrap secret for non-loopback listeners, startup generation/private-file handling and setup disabling after the first account. Added `AP_ADMIN_USER`/`AP_ADMIN_PASSWORD` provisioning with generated-password-once output, forced first-sign-in password change and never-overwrite semantics.
- Added session cookie authentication (`HttpOnly`, `SameSite=Lax`, `Secure` on TLS) with CSRF enforcement on state-changing requests, sign-in/sign-out/session status, password change, recent re-authentication for sensitive credential/provider/worker-token actions, and the optional explicitly-configured legacy `AP_ADMIN_TOKEN` transition path.
- Added the authenticated `/console` shell with sign-in, first-boot setup, password change, setup checklist, credential key, provider/model/project/mapping/worker management and one-time worker token display without browser storage.
- Added persisted `GET /v1/setup-status` with ordered prerequisites and statuses; added `GET /v1/workers` for token-free inspection; tightened project mapping validation to reject disabled/missing models and added credential-purpose collision checks.
- Added local administrator recovery through `control-plane recover-admin`, revoking sessions, resetting the password and recording an audit entry without a static token.
- Added PostgreSQL tests for first admin/duplicate refusal, remote/replay bootstrap proofs, expired/revoked sessions, missing CSRF, re-authentication, provisioning/generated password/never overwrite, setup status empty/partial/invalid/complete, duplicate creation, invalid/disabled mappings, credential collisions, redaction across console/status/read responses, key lifecycle with all stored connections and recovery. Added config and legacy-auth unit tests.
- Added [admin console knowledge note](../../../../docs/knowledge/admin-console.md), credential inventory, manual browser steps, recovery paths, API/domain/OpenAPI updates and README links.

Validation actually run:
- `nix develop -c task validate:fast` passed (project contract, OpenSpec changes, JSON/OpenAPI contracts, repository hygiene, Go tests and `go vet`).
- `nix develop -c bash scripts/validate-migrations.sh` passed (19 tables).
- `nix develop -c task validate:postgres` passed (`scripts/test-local-startup.sh` and all `TestPostgres` tests, including the new console suite).
- `node --check cmd/control-plane/web/chatgpt-settings.js` and `node --check cmd/control-plane/web/console.js` passed; `git diff --check` passed.

Material limitations and follow-up:
- A live browser session and live TLS reverse-proxy deployment were not exercised; HTTP-level tests cover the shell assets and session flow.
- External Forgejo/webhook live connectivity remains represented by configuration/status checks and the existing M1 fixture, not a new live integration run.
- Human Git review of the first-boot trust boundary, session model and legacy-token transition, plus independent validation and archival/spec sync, remain required.

## 2026-12-16 — Archived after human Git merge

- Merged into `main` (PR #4) and synced `admin-console` requirements into `openspec/specs/`. Archived as `openspec/changes/archive/2026-12-16-01-admin-console/`.
