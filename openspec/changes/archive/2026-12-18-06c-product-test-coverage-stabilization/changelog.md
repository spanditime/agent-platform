# Implementation changelog

Records completed work on this change. Planned work remains in `tasks.md`.

## 2026-12-17 — Product coverage baseline, gap closure and stabilization

- Added deterministic coverage tooling: `scripts/test-coverage.sh` (`--unit`, `--postgres`, `--merged`, optional `--with-compose`) and `scripts/check-coverage.mjs` merge Go coverage profiles, print per-package and total coverage, enforce recorded baselines and critical-package floors from `scripts/coverage-thresholds.json`, and report compose probe scenarios separately from Go line coverage. Unit coverage gate is part of `task validate:fast`; PostgreSQL coverage gate is enforced by `scripts/test-postgres.sh` / `task validate:postgres`; merged gate is `task validate:coverage` and `task validate:full`.
- Recorded measured baselines (Go 1.27.4, PostgreSQL 17.12, Node 24.22.3): unit total 18.40% (1395/7578 statements); PostgreSQL total 68.35% (3449/5046), `cmd/control-plane` 68.35%; merged total 60.13% (4557/7578), `cmd/control-plane` 69.18%. Critical domain floors: agentpolicy 90% (92.02%), changequeue 95% (98.37%), integration 95% (100%), projectbot 95% (100%), projectsecret 95% (100%).
- Added `tests/compose/scenarios.json` (13 requirement-mapped scenarios: 9 core, Vault, runner, n8n and agents profiles) and scenario reporting in the coverage script; optional profiles report skipped unless enabled. Full `--with-compose` run passed all 13 scenarios with `core,vault,runner,n8n,agents` profiles.
- Added requirement-to-test coverage matrix and stabilization record in `docs/knowledge/test-coverage.md`; decided baselines/floors/race policy in `docs/decisions/0010-product-test-coverage-gates.md`; updated `docs/architecture/validation.md` and documentation indexes.
- Closed product-surface test gaps with focused unit/adapter/config/worker tests: config secret-file permissions/symlinks/env/validation; Forgejo URL/auth/pagination/content errors; Vault malformed/unauthorized/destroyed/version-mismatch paths; OpenCode claim validation/porcelain parsing/command env isolation; role/policy/capability/path/symlink/authorization edge cases; changequeue parsing/approval/metadata/manifest/readiness ordering; integration gate states; bot scope/branch boundaries; secret TTL/name/env validation; runtime/probe help flags; secret-boundary file/process/redaction edges; environment adapter fail-closed; PostgreSQL open validation; worker config/claim/step naming; control-plane HTTP JSON/provider/key/task/policy helpers.
- Added PostgreSQL/API negative-path coverage in `cmd/control-plane/api_stabilization_integration_test.go`: unauthenticated/legacy/worker bearer denials, malformed JSON/content types/unknown fields, CSRF and expired re-auth rejection plus re-authentication, missing/duplicate/disabled project/model/provider/secret/bot resources, provider key create/rotate/redaction, secret lifecycle/redaction and disabled rotation, bot scope/branch/key rotation/revocation audit behavior, queue scan/blocker errors, console asset headers/CSP, audit persistence and session/state recovery with a fresh pool/handler.
- Added `scripts/test-race-repeat.sh` (`task validate:race`) with `go test -race ./...`, repeated unit/adapter suites (`-count=5`), race-checked PostgreSQL integration suite and repeated stateful PostgreSQL suites (`-count=3`).
- Stabilization fixes with regression tests: broken symlinks now fail closed in `EvaluateWorkspacePaths` (`internal/domain/agentpolicy/guard.go`); `NormalizeRepoPath` rejects empty/trailing segments (`internal/domain/agentpolicy/policy.go`); worker test-step directory names lowercase uppercase letters instead of dropping them (`cmd/agent-worker/main.go`); removed fixed `sleep 2` startup delay from the compose runner profile (`tests/compose/run.sh`) in favor of existing bounded probe polling.

Validation actually run on 2026-12-17:

- `task validate:fast` — passed (project/spec/contract validation, protected-path hook, Go tests, unit coverage gate, `go vet`).
- `task validate:migrations` — passed (38 application tables).
- `task validate:postgres` — passed (`test-local-startup.sh`, all `TestPostgres*`, PostgreSQL coverage gate 68.35%, `cmd/control-plane` floor 65%).
- `bash scripts/test-coverage.sh --merged --with-compose` — passed: merged coverage 60.13%, `cmd/control-plane` 69.18%, all critical floors passed, all 13 compose scenarios passed with `core,vault,runner,n8n,agents` profiles.
- `bash scripts/test-race-repeat.sh` — passed: race detector across all packages, repeated unit/adapter suites (`-count=5`), race-checked PostgreSQL suite, repeated stateful PostgreSQL suites (`-count=3`).
- `go test ./...` and `go vet ./...` — passed (also covered by the targets above).

Material limitations and skipped checks:

- `task validate:integration` and `task validate:full` were not run directly in this pass; equivalent Go, PostgreSQL, migration, validation and compose commands above were run. The live OpenCode/DeepSeek/ChatGPT and `tests/fixtures/forgejo/*.sh` fixtures remain opt-in and require external/provider/flake tooling; compose profiles use mock inference and protocol probes instead.
- `internal/worker/workspace` and `cmd/environment-worker` remain without meaningful host unit coverage (placeholder/fixture-only paths); docker sandbox/environment provisioning is a later iteration.
- Admin console coverage is HTTP/asset-level without live browser automation; Vault is verified only in dev-mode KV v2 on an isolated compose database.
- Coverage profiles are temporary artifacts; only thresholds, scenario manifest and the knowledge record are committed. Independent validation and human Git review remain required before spec sync/archive.
