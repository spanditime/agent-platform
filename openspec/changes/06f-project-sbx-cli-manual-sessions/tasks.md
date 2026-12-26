# Tasks

## 1. Credentials and connection policy

- [x] 1.1 Add a migration and domain model for project-scoped manual-development credentials (hashed, one-time display, rotation, revocation, audit) and per-project connection selection (reuse worker connections vs separate manual-development connections).
- [ ] 1.2 Add admin API and console metadata/controls for creating/rotating/revoking manual-development credentials and selecting/switching connections; enforce project binding and reject admin, approval, merge, protection and cross-project use. (Admin API and enforcement implemented; admin console controls pending.)
- [x] 1.3 Implement short-lived grant brokerage for manual sessions over reused worker connections or separate admin-configured manual connections; keep long-lived provider/Forgejo/database credentials out of CLI, sandbox, logs and audit.

## 2. Manual session persistence and API

- [x] 2.1 Add persisted manual agent session/event storage with stable session ID, operator, project, revision, role/model, profile revision, sandbox identity, state transitions and redacted events/results, explicitly separate from jobs/attempts/leases/approvals.
- [x] 2.2 Add authenticated session endpoints for create/list/inspect/resume/terminate and state/event reporting; validate exact project revision and sandbox profile resolution via the control-plane Git broker or project registry.
- [x] 2.3 Enforce that manual sessions cannot satisfy task completion, fencing or approval gates, and audit create/resume/terminate and denied actions without exposing secret values.

## 3. CLI and sandbox parity

- [x] 3.1 Add the `agent-platform`/`ap` CLI executable with private config loading (`AP_SERVER_URL`, project ID, credential file) and session commands (create/list/inspect/resume/exec or attach/stop).
- [x] 3.2 Resolve and create the interactive sandbox with the same project profile inputs as worker attempts (image, writable allowlist, read-only runtime/toolchain, resource limits, egress, preflight and bounded cleanup); skip only automated task-scope/protected-path/pre-commit checks in interactive mode.
- [x] 3.3 Fail closed when `sbx`, daemon or image is unavailable; scope Git grants to a feature branch; ensure no stable-branch merge authority and cleanup on terminate/failure.
- [x] 3.4 Add unit/API/PostgreSQL tests for credentials, connection selection, brokerage/redaction, session persistence/resume/termination, profile parity and manual-session non-authorization boundaries.

## 4. Agent validation and handoff

- [ ] 4.1 Using the deployed sandbox-in-sandbox environment from `06e-sbx-in-sbx-test-deployment`, have an agent create, inspect, resume and terminate a persisted manual session through the CLI with a manual-development credential.
- [ ] 4.2 Verify and record profile parity with a worker attempt, granted connection use (reuse and separate modes), confinement negative checks, redaction and cleanup in dated `docs/knowledge/` evidence.
- [ ] 4.3 Run the relevant `task validate:*` targets and coverage gates, update `changelog.md` with actual results and limitations, update roadmap/docs, and submit for human Git review.

## Workflow follow-up

- Obtain human review of the credential scope, connection-selection boundary and session schema before implementation.
- Keep the manually launched sandbox confined and non-authoritative for approvals/merges.
- Sync the accepted `manual-sandbox-cli` capability into `openspec/specs/` and archive after implementation, independent validation and human Git review.
