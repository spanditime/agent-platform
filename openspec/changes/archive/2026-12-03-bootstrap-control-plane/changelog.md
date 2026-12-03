# Implementation changelog

Records completed work on this change. Planned work remains in `tasks.md`.

## 2026-12-03 — Repository bootstrap

- Decomposed the baseline into product, architecture and decision docs; added the provisional project manifest, roles, policies, roadmap and OpenSpec setup.
- Pinned the development flake and initialized seven project-local OpenSpec skills.
- Verified: OpenSpec validation passed. No application behavior was delivered in this step.

## 2026-12-03 — M0 foundation

- Added the Go module, non-ready control-plane scaffold, explicit worker/adapter failures, configuration validation, pgx boundary, contract schemas, managed-project flake and initial SQL migration.
- Recorded versioned OpenCode, Forgejo/runner and n8n research with disposable fixtures and ADR 0002.
- Verified: `task build`, `task validate:fast` and `task validate:migrations` passed; OpenCode cancellation and Forgejo rejection fixtures passed. M1 execution and integration remain pending.

## 2026-12-03 — Change logging workflow

- Added the actual-work changelog requirement to the change spec, project rules, OpenSpec guidance, governance policy and lifecycle docs; project validation now requires a log when tasks are checked off.
- Verified: `task validate:fast` passed, including OpenSpec validation, project validation, schema checks, `go vet` and Go tests.

## 2026-12-03 — M1 API registration and leases

- Connected control-plane startup to PostgreSQL and added separate admin, worker and integration credentials. Added authenticated project registration, bootstrap task submission, task reads and approval write/read APIs; source commits, task revisions and reviewed commits persist.
- Added transactional worker registration, claim, heartbeat, fenced completion and expired-lease reconciliation. Expired attempts become stale and cannot be reclaimed automatically.
- Verified: `task validate:fast` passed after the API implementation. A disposable PostgreSQL test passed for unauthorized requests, bootstrap marking, revision reads, concurrent duplicate claims, heartbeat, deterministic fake-result completion, duplicate completion and stale/expired token rejection.

## 2026-12-03 — M1 disposable worker runtime

- Added exact-baseline Git checkout, a project-flake OpenCode adapter with isolated home, explicit credential environment, version probing, process-group cancellation and captured output/exit/revision data. Connected the disposable-fixture worker to the API with heartbeats and result submission.
- Verified: pinned managed-project flake supplied OpenCode 2.4.1; adapter probe, invalid-model output capture and bounded cancellation tests passed. A disposable PostgreSQL/API/worker fixture persisted the baseline and executable version for an expected invalid-model failure. This profile accepts local fixture repositories only; unrestricted project execution remains unavailable pending isolation verification.

## 2026-12-03 — M1 Forgejo integration gate

- Added admin-only draft PR publication, branch protection verification, PR/review/status observation, CI actor matching, exact-head approval checks and merge reconciliation. Repeated publication and reconciliation are idempotent for a recorded PR; worker result claims cannot set approval or CI state.
- Verified: PostgreSQL gate tests passed for duplicate publication, CI actor mismatch, approval matching, repeated merge reconciliation and rejection of an unauthorized observed merge. The pinned Forgejo 17.0.2 fixture passed adapter tests for protection, PR, review, status, lookup and draft creation. An actual isolated Actions Runner job remains unverified.

## 2026-12-03 — M1 delivery fixture

- Added signed, deduplicated Forgejo event recording and native Actions status provenance checks. The disposable fixture now carries an OpenCode-produced file through restricted worker branch push, control-plane draft PR publication, runner CI, human review and observed merge; it restarts the control plane and repeats reconciliation.
- Verified: `task validate:full` passed, including OpenSpec, Go, contract, migration and PostgreSQL checks plus the API-only OpenCode/Forgejo/runner delivery fixture. PostgreSQL tests covered duplicate events and claims, stale completion and unauthorized merge rejection. External provider calls and production isolation tests were skipped: the agent used a local mock model, and the trusted fixture runner used a host label. The worker refuses non-fixture execution profiles.
- Final review added an implemented-route OpenAPI document, serialized PR publication, bounded PR lookup and a persisted restart recovery check. The PostgreSQL suite and end-to-end Forgejo fixture passed again after those edits.
- The n8n integration token is optional; the full delivery fixture runs without it. Admin and worker credentials remain required.
