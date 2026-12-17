# Testing and definition of done

Taskfile targets: validate:fast, validate:full, validate:integration, validate:architecture, validate:specs. Unit tests for state transitions, graph, policies and scheduler; real PostgreSQL integration tests for concurrent claims, fencing, migrations and outbox; adapter contract tests with fixtures; end-to-end disposable Forgejo/runner/OpenCode smoke test (real provider test opt-in, budgeted). Test cancellation, crash between external action and DB commit, duplicated/out-of-order webhooks, stale CI/approval, unauthorized actions, path traversal, secrets redaction and cleanup. No production credentials in tests. Report skipped tests explicitly. Every change updates affected specs, tests and ADRs; independent CI must pass before review. No placeholder success responses for unimplemented integrations.

Current M1 fixture status: `validate:fast` checks Go code, OpenSpec, contracts and repository hygiene. `validate:migrations` applies SQL to disposable PostgreSQL. `validate:postgres` starts a disposable local API and exercises HTTP authentication and PostgreSQL integration tests. `validate:integration` runs the ChatGPT failure fixture, the successful OpenAI-compatible OpenCode fixture, the worker commit path, the Forgejo API checks and the joined worker-to-PR delivery flow. `validate:full` combines these checks. The checks use disposable local services and no production credentials; a live provider account and a production worker profile remain outside them.

| Task command | Current state |
| --- | --- |
| `task dev` | Opens the pinned Nix development shell |
| `task build`, `task test`, `task lint` | Compile Go executables, run Go tests, and run Go vet |
| `task validate:project` | Parses and checks the provisional manifest, roadmap, roles, skills and policy references |
| `task validate:specs` | Runs OpenSpec change validation |
| `task validate:contracts` | Validates JSON Schemas and normalized event fixtures |
| `task validate:migrations` | Applies SQL to disposable PostgreSQL |
| `task validate:postgres` | Verifies local API startup, readiness/authentication, claims, Git broker and integration gates |
| `task validate:architecture` | Checks repository hygiene and required documentation paths |
| `task validate:fast` | Runs available Go, project, schema and documentation checks |
| `task validate:integration` | Runs the disposable worker, provider, Forgejo and Actions delivery fixtures |
| `task validate:compose` | Runs the Docker Compose core probe stack (optional `--with-vault`, `--with-runner`, `--with-n8n`, `--with-agents`, `--all` profiles) without an agent/model |
| `task validate:full` | Runs every disposable local check available in this repository |

The Docker Compose harness (`tests/compose/`) is the combined service-level probe suite: PostgreSQL 17 + migrations, pinned Forgejo 17.0.2, control plane, mock OpenAI-compatible provider, probe worker and seeded credential-free repositories, with profile-gated Vault, Forgejo Runner, n8n and worker startup smoke. Probes share the control-plane loopback namespace and use protocol probes rather than OpenCode or a live model; optional profiles are skipped and reported when not enabled. See [tests/compose/README.md](../../tests/compose/README.md) and the [compose test harness note](../knowledge/compose-test-harness.md).
