# Implementation changelog

Records completed work on this change. Planned work remains in `tasks.md`.

## 2026-12-16 — Stable-branch change discovery, projections, readiness and delivery queue

- Added migration `000010_change_delivery_queue` (five tables; 38 application tables total): `project_scans`, `project_changes`, `project_tasks`, `project_blockers` and `delivery_queue`, keyed by project and exact source revision with stale projection handling, stable project-scoped blocker keys, deduplicated observations/resolution fields and once-only job linkage.
- Added `internal/domain/changequeue` pure parsing/readiness package: `project.yaml` manifest parsing, numbered active-change validation excluding `archive/`, proposal/spec/design/tasks/plan-approval parsing, checkbox and nested-list parsing, inline task/change metadata (`id`, `dependsOn`, `conflictKeys`, acceptance criteria, workload kind, role, secrets, protected paths), forward-compatible unknown metadata, malformed checkbox/metadata errors and first-failed-condition readiness ordering.
- Added Forgejo adapter `Branch`, `Contents`, `FileContent` and pinned `MergePull` methods with an `httptest` unit test. The stable-branch scanner reads the exact revision through Forgejo contents or a test source and records parse errors/missing artifacts as blockers instead of empty successful scans.
- Implemented readiness and blocker lifecycle: approved plan marker, remaining tasks, delivered/archived dependencies, unresolved blockers/conflict keys, role/model capability compatibility and available required secrets; blocker creation, deduplication, human resolution, rescan resolution and reopen on a new revision.
- Implemented deterministic delivery queue dispatch through the existing `task_definitions`/`jobs` path with project concurrency from `project.yaml`, one active task per change, conflict-key checks, prevented silent skipping after failure, and idempotent duplicate scans/dispatches.
- Integrated `complete`, `publish`, `reconcile` and new `POST /v1/jobs/{id}/merge`: failed attempts/CI/moved heads/policy denials stop the change with blockers; merge requires exact reviewed head, human approval, independent CI, Forgejo approval and verified branch protection; worker/bot/queue self-approval is denied; merge records delivery once, rescans the new stable revision and dispatches the next eligible change. Duplicate reconcile/merge and duplicate webhook deliveries are idempotent, including an external-merge-before-DB-record scenario.
- Added API routes `POST /v1/projects/{id}/scan`, `GET /v1/projects/{id}/queue`, `POST /v1/projects/{id}/queue/dispatch`, `GET /v1/projects/{id}/blockers`, `POST /v1/projects/{id}/blockers/{blockerId}/resolve` and `POST /v1/jobs/{id}/merge`; added an admin console "Change delivery queue" board with readiness/blocker/job explanation and blocker resolution controls without exposing secrets.
- Added repository-shaped fixtures under `tests/fixtures/change-delivery-queue/` (complete, missing plan, blocked dependency, incompatible model, continuation/duplicate webhook external merge covered by PostgreSQL tests) and disposable runner `queue-delivery.sh`, wired into `Taskfile.yml` `validate:integration`.
- Documented decisions in [ADR 0009](../../../../docs/decisions/0009-change-delivery-queue.md) and evidence in [change delivery queue note](../../../../docs/knowledge/change-delivery-queue.md); updated domain/persistence, API, scheduling, project contract, decision/knowledge indexes and OpenAPI.

Validation actually run on 2026-12-16 (local Go 1.27.4 via installed toolchain, Node 20, PostgreSQL 17; `nix`/`task` not installed in this sandbox):

- `go test ./...` — passed (all packages, including new domain/adapter tests and PostgreSQL queue tests were run separately below).
- `go vet ./...` — passed.
- `bash scripts/validate-migrations.sh` — passed (38 application tables).
- `bash scripts/test-postgres.sh` — passed all `TestPostgres*` tests, including `TestPostgresChangeQueueProjectionsReadinessAndIdempotency`, `TestPostgresChangeQueueDeliveryMergeContinuationAndIdempotency` and `TestPostgresChangeQueueFailureStopsWithoutSkipping`.
- `bash tests/fixtures/change-delivery-queue/queue-delivery.sh` — passed.
- `bash scripts/test-local-startup.sh` — passed.
- `node scripts/validate-project.mjs` (with a local YAML→JSON `yq` shim because the environment lacked go-yq) — passed.
- OpenAPI YAML parsed with `gopkg.in/yaml.v3` — passed.
- `git diff --check` — passed.

Material limitations and skipped checks:

- `task validate:fast`, `task validate:postgres` and `task validate:integration` were not runnable directly because Nix and Taskfile tooling were absent; equivalent Go, validator, migration, startup and queue fixture commands were run instead. `check-jsonschema`/OpenSpec CLI contract checks were not run.
- Live Forgejo fixtures (`tests/fixtures/forgejo/*.sh`), Forgejo Runner and OpenCode/DeepSeek integration fixtures were not run because those binaries/services were unavailable; Forgejo adapter behavior was covered by httptest unit tests and the queue PostgreSQL tests used an in-process Forgejo API stub.
- No live browser automation; the admin console queue HTML/JS presence and HTTP behavior are covered by tests.
- Scan source adapter covers Forgejo contents API at an exact revision; local bare Git and other forges are follow-on adapters.
- Human Git review of the discovery/readiness contract and merge boundary, independent validation, spec sync and archival remain required before considering `06a-change-delivery-queue` delivered.
