# Change delivery queue evidence

Status: implemented in iteration `06a-change-delivery-queue`, 2026-12-16, synced into `openspec/specs/change-delivery-queue/spec.md` and archived as `openspec/changes/archive/2026-12-18-06a-change-delivery-queue/` (pending human Git review and merge).

## Implemented behavior

- Migration `000010_change_delivery_queue` adds five tables (38 application tables total): `project_scans`, `project_changes`, `project_tasks`, `project_blockers` and `delivery_queue`, keyed by project and exact source revision, with deterministic task/blocker IDs and a unique job link.
- Stable-branch scanning reads `project.yaml` and non-archived numbered changes under the configured changes path at an exact revision through the Forgejo contents API (or a test source), parses proposal/spec/design/tasks/plan-approval without executing repository code, indexes tasks and metadata, and records parse errors and blockers instead of treating failures as empty success.
- Readiness follows the documented order: complete approved plan, remaining tasks, delivered dependencies, no unresolved blockers/conflict keys, compatible role/model capabilities and available required secrets. The first failed condition is the delivery-queue blocking reason; `project_blockers` stores all concrete blockers with stable keys and lifecycle state.
- Delivery dispatch creates jobs through `task_definitions` and `jobs` using deterministic task-definition IDs and source revision, enforces per-project `execution.maxParallelAgents`, one active task per change and conflict keys, and surfaces waiting/failed reasons instead of skipping unrelated work.
- Reconcile and merge observation update queue state, record a delivery once and, when merged, rescan the stable branch and dispatch the next eligible change. Merge through the configured Forgejo service identity requires gate state `approved` (exact head, human approval, independent CI, Forgejo approval and verified branch protection); workers/bots/queue cannot create approvals.
- Admin routes: `POST /v1/projects/{id}/scan`, `GET /v1/projects/{id}/queue`, `POST /v1/projects/{id}/queue/dispatch`, `GET /v1/projects/{id}/blockers`, `POST /v1/projects/{id}/blockers/{blockerId}/resolve`, `POST /v1/jobs/{id}/merge`. The admin console adds a change delivery queue board and blocker resolution controls without exposing secret values.

## Validation actually run

- `go test ./internal/domain/changequeue ./internal/adapters/forgejo ./cmd/control-plane` (disposable unit/adapter tests) — passed.
- `bash scripts/validate-migrations.sh` with local PostgreSQL 17 — passed (38 application tables).
- `bash scripts/test-postgres.sh` with local PostgreSQL 17 — passed all `TestPostgres*` tests including the three new `TestPostgresChangeQueue*` integration tests.
- `bash tests/fixtures/change-delivery-queue/queue-delivery.sh` — passed.
- `go vet ./...` and `git diff --check` — passed (recorded in changelog when final run completes).

## Material limitations and skipped checks

- Live Forgejo integration fixtures (`tests/fixtures/forgejo/*.sh`) and the full `task validate:integration` suite require Forgejo, Forgejo Runner, OpenCode and Nix tools that were not available in this sandbox; they were not run. Adapter methods were covered by an httptest unit test and PostgreSQL queue tests used an in-process Forgejo API stub.
- Nix/Taskfile validation targets were not available directly (`nix`/`task` not installed in this sandbox); equivalent Go/node/shell commands were run instead and noted above.
- Live browser automation was not run; the console queue HTML/JS asset presence and HTTP behavior are covered by tests.
- Scan/merge continuation currently covers the Forgejo contents API source adapter; local bare Git or other forges are follow-on adapter work.
