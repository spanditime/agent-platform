# Testing and definition of done

Taskfile targets: validate:fast, validate:full, validate:integration, validate:architecture, validate:specs. Unit tests for state transitions, graph, policies and scheduler; real PostgreSQL integration tests for concurrent claims, fencing, migrations and outbox; adapter contract tests with fixtures; end-to-end disposable Forgejo/runner/OpenCode smoke test (real provider test opt-in, budgeted). Test cancellation, crash between external action and DB commit, duplicated/out-of-order webhooks, stale CI/approval, unauthorized actions, path traversal, secrets redaction and cleanup. No production credentials in tests. Report skipped tests explicitly. Every change updates affected specs, tests and ADRs; independent CI must pass before review. No placeholder success responses for unimplemented integrations.

Current M0 status: `validate:fast` checks Go code, OpenSpec, contracts and repository hygiene. `validate:migrations` applies SQL to disposable PostgreSQL. `validate:full` and `validate:integration` return nonzero until the M1 runtime/database and disposable-service fixtures are complete.

| Task command | Current state |
| --- | --- |
| `task dev` | Opens the pinned Nix development shell |
| `task build`, `task test`, `task lint` | Compile Go executables, run Go tests, and run Go vet |
| `task validate:project` | Parses and checks the provisional manifest, roadmap, roles, skills and policy references |
| `task validate:specs` | Runs OpenSpec change validation |
| `task validate:contracts` | Validates JSON Schemas and normalized event fixtures |
| `task validate:migrations` | Applies SQL to disposable PostgreSQL |
| `task validate:architecture` | Checks repository hygiene and required documentation paths |
| `task validate:fast` | Runs available Go, project, schema and documentation checks |
| `task validate:full`, `task validate:integration` | Return nonzero until runtime/database and disposable-service fixtures exist |
