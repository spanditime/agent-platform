# Implementation changelog

Records completed work on this change. Planned work remains in `tasks.md`.

## 2026-12-26 — Manual credentials, sessions, brokerage and CLI (partial)

- Added migration `000013_manual_sessions` (45 application tables total): `manual_credentials`, `project_manual_connections`, `manual_sessions`, `manual_session_events` and `manual_audit`. Manual sessions are separate from jobs/attempts/leases/approvals.
- Added project-scoped manual-development credentials: one-time token display, SHA-256 hash storage, rotate/revoke immediately invalidating prior tokens, and audit of create/rotate/revoke/session/denied actions.
- Added per-project connection selection (`reuse` worker model mapping vs `separate` provider/model) with validation, plus optional encrypted Forgejo authorization. Session creation brokers a short-lived inference grant token (one hour) and feature-branch name; no long-lived provider/Forgejo/database credential is returned to the CLI.
- Added manual session API (manual-credential bearer auth, project bound): create/list/inspect/resume/stop/events; exact revision profile resolution via `project.yaml` and shared `isolation.ParseProfile`; state transitions and redacted event payloads; manual evidence cannot create jobs/attempts/leases/approvals.
- Added a loopback manual inference proxy (`POST /v1/manual-inference/{id}/chat/completions`) that validates the session grant and forwards to the configured provider with the server-held key.
- Added `cmd/agent-platform` CLI (`manual create|ls|inspect|resume|exec|stop`) with private config/token-file loading, fail-closed sandbox launch, cleanup on launch/report failure, and injectable sandbox launcher for tests.
- Added PostgreSQL integration test `TestPostgresManualSessionsCredentialsConnectionBrokerageAndNonAuthorization` and CLI unit tests.

Validation actually run on 2026-12-26:

- `go test ./...` — passed.
- `go vet ./cmd/... ./internal/...` — passed.
- `bash scripts/validate-migrations.sh` — passed (45 application tables).
- `bash scripts/test-postgres.sh` — passed all `TestPostgres*` tests; Postgres coverage gate passed (68.66% ≥ 68.33% baseline).
- `task validate:fast` — passed.

Additional polish added 2026-12-26:

- Added admin console "Manual development" controls for credential create/list/rotate/revoke and connection selection (mode + separate provider/model), with one-time token display and no long-lived secret display; covered by console assertions in the Postgres integration test.
- Added a manual Git broker route `/v1/manual-git/{session}/{path...}` authenticated by a session-scoped short-lived Git grant, permitting pushes only to the session feature branch `manual/<session>` and using the server-held Forgejo credential (or the encrypted separate manual credential).
- Added a first-in-use operator runbook at `docs/knowledge/first-in-use-operator-runbook.md`.

Material limitations / remaining:

- Agent-driven validation inside the deployed `06e` sandbox-in-sandbox environment (tasks 4.1–4.3), profile/confinement evidence and docs updates remain pending.
- Human Git review, independent validation, spec sync into `openspec/specs/` and archival remain required before considering `06f` delivered.
