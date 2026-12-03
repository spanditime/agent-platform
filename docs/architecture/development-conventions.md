# Development conventions

Status: approved target, with implementation details to be fixed in reviewed changes.

- Keep domain logic independent of HTTP, SQL and provider SDKs; put interfaces at external boundaries.
- Use Go standard-library HTTP and a PostgreSQL driver such as pgx; pin compatible versions during bootstrap.
- Validate configuration and paths; do not commit credentials or log API secrets.
- Implement one independently reviewable vertical slice at a time with affected specs, tests and decisions. Active OpenSpec changes are numbered iterations (`NN-kebab-case`, or `NNa-kebab-case` when inserting before the next number) in planned execution order; numbers are stable and never reused. See [AGENTS.md](../../AGENTS.md#numbered-iterations).
- Use disposable services to verify external adapters; fake adapters support deterministic tests.
- Run the relevant [Taskfile](../../Taskfile.yml) validation target and report skipped tests explicitly.

Source: [repository layout](repository-layout.md), [validation requirements](validation.md), [working agreement](../decisions/working-agreement.md).
