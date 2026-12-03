# M0 scaffold evidence

Status: historical M0 scaffold snapshot, 2026-12-03. Statements below describe the tree at that checkpoint and are not the current route or runtime inventory. Current M1 behavior and verification are recorded in the [M1 operator walkthrough](m1-operator-walkthrough.md) and the [archived change changelogs](../../openspec/changes/archive/2026-12-03-bootstrap-control-plane/changelog.md).

- The platform [flake](../../flake.nix) pins Go 1.27.4, OpenSpec 2.3.0, Task, JSON Schema tooling and PostgreSQL 17.12. The [managed-project template](../../templates/managed-project/flake.nix) pins OpenCode 2.4.1 separately.
- The [Go module](../../go.mod) pins pgx v5.13.0. Three executables compile. The control-plane scaffold exposes liveness at `/healthz`, returns 503 at `/readyz`, and returns 501 for `/v1/` application routes. Agent and environment workers exit with explicit unavailable errors until their M1/M5 protocols exist.
- `internal/config` rejects missing or malformed PostgreSQL URLs and invalid listen ports. The runtime capability probe rejects missing or incompatible project-provided OpenCode; it does not fall back to a host binary or claim cancellation has been verified.
- `task build`, `task validate:fast` and `task validate:migrations` passed. The migration check applied [000001](../../migrations/000001_bootstrap.up.sql) to disposable PostgreSQL and found 11 tables. [JSON Schemas](../../contracts/project/schema.json) and n8n event fixtures passed `check-jsonschema`.
- Full M1 integration behavior, real adapters, independent CI and the production migration runner remain pending. No runtime is ready for task execution.
