# Tasks

## 1. Coverage baseline and gates

- [x] 1.1 Add coverage collection/merge/report commands for Go packages and compose probe scenarios; record the initial baseline and skipped/uncovered packages in `docs/knowledge/test-coverage.md`.
- [x] 1.2 Define and implement non-regression plus critical-package coverage thresholds in validation scripts/Taskfile, failing clearly when a threshold is missed; record the rationale and measured baseline in a decision note or ADR.
- [x] 1.3 Add a requirement-to-test coverage matrix for implemented capabilities and explicitly list gaps, known skips and follow-ups.

## 2. Product surface test gap closure

- [x] 2.1 Add missing domain/adapter tests for malformed inputs, edge cases and contract failures in `internal/domain/*`, `internal/adapters/*`, config and worker boundaries.
- [x] 2.2 Add missing PostgreSQL/API tests for auth/session/CSRF/re-auth denials, validation errors, missing/disabled resources, provider/model credential key lifecycle, worker claims/fencing, integration gates, webhooks/reconcile and restart recovery.
- [x] 2.3 Add missing tests for secret local/Vault boundaries/redaction, bot scopes/audit/human-authority preservation, change queue readiness/blockers/continuation and admin console API/assets.
- [x] 2.4 Promote or add compose probe scenarios from `06b-docker-compose-test-harness` to close cross-service coverage gaps and document why any remaining integration fixture stays opt-in.

## 3. Determinism, race and stabilization

- [x] 3.1 Add race-detector and targeted repeat-run validation (`-race`, `-count=N`) with documented environment constraints and clear failure output.
- [x] 3.2 Audit tests/fixtures for sleeps, shared global state, ordering assumptions, leaked temp files/processes/containers and nondeterministic IDs; replace with bounded polling, isolation and deterministic fixtures.
- [x] 3.3 Run the stabilization pass against existing suites, fix reproducible product/flake defects found with regression tests, and escalate any material behavior/security change to a separate reviewed proposal.

## 4. Evidence, documentation and handoff

- [x] 4.1 Update `docs/architecture/validation.md`, `Taskfile.yml` and knowledge notes with coverage commands, thresholds, race/repeat instructions, compose prerequisites and known limitations; update `changelog.md` with actual results.
- [x] 4.2 Run the available validation targets (`validate:fast`, `validate:postgres`, `validate:compose`, race/repeat checks or documented equivalents), record actual coverage and results, and list remaining known issues/skips.
- [x] 4.3 Refresh roadmap/decision links and submit for independent validation and human Git review.

## Workflow follow-up

- Obtain human Git review of coverage thresholds, validation gate changes and stabilization scope before implementation.
- After implementation, independent validation and human review, sync accepted behavior and archive this change with its changelog.
