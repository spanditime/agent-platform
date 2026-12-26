# Implementation changelog

Records completed work on this change. Planned work remains in `tasks.md`.

## 2026-12-26 — Harness scaffolding and deployment evidence (partial)

- Added `scripts/sbx-in-sbx-deployment.sh` (and `task validate:sbx-deployment`) implementing prerequisite checks, a clean sibling-creation probe skip (`SKIPPED (not run): ...`), the `sbx` interface fixture, the full compose stack with Forgejo runner, and the negative-path PostgreSQL suite.
- Verified in this environment: the harness reports `SKIPPED (not run): sibling sandbox creation unavailable: error: not signed in to Docker`; `sbx diagnose --format json` shows `authentication` fail with hint `sbx login`; `bash tests/compose/run.sh --with-runner` passed (`Compose probe suite passed`, Forgejo Runner workflow probe passed); `bash scripts/test-postgres.sh` passed (68.9% coverage); migrations validated (46 tables).
- Added an interactive `sbx login` flow with worker health reporting and web-UI notification: worker probes `sbx diagnose --format json`, reports `sandboxLoginRequired` via `POST /v1/workers/{id}/health`, polls login requests, runs `sbx login` (device code/URL) and streams status back; control plane persists login sessions (`worker_sandbox_logins`) and exposes admin/worker endpoints plus a console "Worker sandbox login" notice/button.
- Recorded evidence and limitations in `docs/knowledge/sbx-in-sbx-deployment.md`.

Material limitations:

- Sibling microVM creation requires a signed-in host Docker Sandboxes daemon; it was unavailable in this environment (`sbx create shell` -> `error: not signed in to Docker`). Full positive flow with a real sibling microVM, Forgejo/runner and agent-driven validation (tasks 2.1-3.2) remains open until the operator signs in.
- Human Git review, evidence review and archival remain required before considering `06e` delivered.
