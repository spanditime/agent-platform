# Change delivery queue fixtures

These repository-shaped fixtures back `TestPostgresChangeQueue*` scenarios:

- `complete/`: approved numbered change with remaining task, conflict key and spec.
- `missing-plan/`: active change without `plan-approval.yaml`, design or spec.
- `blocked-dependency/`: approved change whose task depends on `05-first`.
- `incompatible-model/`: approved change used with a model missing required capabilities.
- `continuation/`: archived first change plus an approved second change for post-merge continuation.

`queue-delivery.sh` runs the parser/readiness unit tests and the PostgreSQL queue integration tests against a disposable cluster (including duplicate webhook and external-merge recovery cases).
