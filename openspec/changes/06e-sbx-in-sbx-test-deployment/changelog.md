# Implementation changelog

Records completed work on this change. Planned work remains in `tasks.md`.

## 2026-12-26 — Harness scaffolding and deployment evidence (partial)

- Added `scripts/sbx-in-sbx-deployment.sh` (and `task validate:sbx-deployment`) implementing prerequisite checks, a clean sibling-creation probe skip (`SKIPPED (not run): ...`), the `sbx` interface fixture, the full compose stack with Forgejo runner, and the negative-path PostgreSQL suite.
- Verified in this environment: the harness reports `SKIPPED (not run): sibling sandbox creation unavailable: error: not signed in to Docker`; `sbx diagnose --format json` shows `authentication` fail with hint `sbx login`; `bash tests/compose/run.sh --with-runner` passed (`Compose probe suite passed`, Forgejo Runner workflow probe passed); `bash scripts/test-postgres.sh` passed (68.9% coverage); migrations validated (46 tables).
- Added an interactive `sbx login` flow with worker health reporting and web-UI notification: worker probes `sbx diagnose --format json`, reports `sandboxLoginRequired` via `POST /v1/workers/{id}/health`, polls login requests, runs `sbx login` (device code/URL) and streams status back; control plane persists login sessions (`worker_sandbox_logins`) and exposes admin/worker endpoints plus a console "Worker sandbox login" notice/button.
- Recorded evidence and limitations in `docs/knowledge/sbx-in-sbx-deployment.md`.

## 2026-12-26 — Signed-in sbx validation run

The operator signed in to `sbx`; re-ran the deployment validations:

- `sbx diagnose --format json`: authentication `pass` (`authenticated`).
- `bash tests/fixtures/isolation/sbx-interface.sh` — passed (default-deny egress present, host-daemon egress policy enabled, bounded sibling create/remove, no leftover sandbox).
- `bash scripts/sbx-in-sbx-deployment.sh --require` — passed: sbx interface; `tests/compose/run.sh --with-runner` (`Compose probe suite passed`, Forgejo Runner workflow probe passed); `scripts/test-postgres.sh` all Postgres suites passed (coverage 68.93% >= 68.33%).
- `SBX_STATE_DIR="$PWD/.ap-sbx-state" ./sbx/setup-sbx.sh deployment-test --name ap-dogfood-deploy-test` — passed: side-by-side sandbox created with the project kit profile, preflight confinement passed, runtime `opencode v2.6.4` + `nix 2.34.9`, workspace host visibility/read-write verified, disposable PostgreSQL migrations + control plane health/readiness + pending `docker-sandbox` worker registration verified with token redaction, cleanup removed the sandbox.
- Fixed an in-sandbox operator defect found during the run: host-daemon forwarding from the dev sandbox cannot see sandbox `/tmp`; `sbx/setup-sbx.sh` now supports `SBX_STATE_DIR` + `SBX_STATE_HOST_DIR` (host-visible state) and handles state-inside-workspace preflight. Documented in `sbx/README.md`, `docs/knowledge/sbx-in-sbx-deployment.md` and the operator runbook.
- Updated 06e task checkboxes for verified harness/evidence/cleanup/verification work; full worker-claim→confined-sibling-microVM→inference/Forgejo/CI/merge and sbx-shape negative paths remain open.

Material limitations:

- Compose probe still uses the disposable-fixture worker (no OpenCode live model or real sibling microVM inside the compose stack), and `deployment-test` verifies sandbox creation/preflight/runtime and pending worker registration rather than a full claimed attempt. Full positive flow with a real sibling microVM, Forgejo/runner and agent-driven attempt (tasks 2.1-2.2) remains open.
- Human Git review, evidence review and archival remain required before considering `06e` delivered.
