# Design

## Context

Existing validation targets cover Go tests, PostgreSQL integration tests, project/contract checks and disposable integration fixtures. Recent iterations added many routes and domain packages, plus the compose test harness proposed in `06b-docker-compose-test-harness`. Coverage is not measured as a gate, tests use some shared database reset helpers and process-global setup, and host-dependent fixtures can be skipped or flaky. The stabilization pass must improve confidence without weakening checks or changing product behavior silently.

## Coverage model and thresholds

- Generate `go test -coverprofile` output for unit/integration packages and a merged report using Go tooling (`go tool cover -func` and `-html` optional artifact under temporary output, never committed). Compose probes report scenario coverage by capability/requirement ID separately from Go line coverage.
- Record the measured baseline in `docs/knowledge/test-coverage.md` before setting gates. Enforce: no regression below the recorded total baseline, and configured minimum line-coverage floors for critical domain/policy packages (`internal/domain/*`) and control-plane handlers selected from the measured baseline in an ADR or validation doc. Packages without meaningful executable statements are reported separately rather than gamed.
- Coverage is evidence, not a substitute for negative-path, security-boundary and redaction assertions.

## Coverage matrix and gap closure

Maintain `docs/knowledge/test-coverage.md` (or a dedicated matrix table) mapping capabilities/requirements to:

- domain unit tests (pure parsing/readiness/policy/gate logic);
- adapter contract tests (Forgejo, Vault, OpenCode fixtures/mocks);
- PostgreSQL integration tests (state transitions, idempotency, fencing, restart, redaction);
- compose probe scenarios (06b) for cross-service boundaries;
- explicit gaps/known skips with reason and follow-up owner.

Gap closure focuses on product surfaces with missing or thin coverage: unauthenticated/CSRF/re-auth denials, malformed input validation, missing/disabled resources, duplicate/out-of-order events, crash/restart recovery, secret redaction scans, protected-path negative cases, queue blocker lifecycle and continuation, console asset/UI response checks, migration application and CLI recovery/configuration paths.

## Determinism and stabilization

- Add race detector runs for Go packages where the runtime supports `-race`; keep compose probes isolated from host race limitations and record results.
- Add repeat runs (`go test -count=N` for targeted stateful packages and compose rerun check) to detect shared database/project state, ordering assumptions, timing flakes and leaked goroutines/processes/containers.
- Replace timing sleeps with readiness/condition polling, use deterministic IDs/revisions/timeouts, isolate test fixtures by project/event/worker IDs, clean up temporary directories/files/containers, and preserve sanitized failure logs.
- Any real product defect found is fixed with a regression test in the smallest scope; behavior changes that alter accepted requirements or security boundaries stop for a separate reviewed OpenSpec proposal/ADR. Flaky tests are fixed at source, not globally skipped; legitimate environment skips remain explicit and reported.

## Reporting and handoff

The stabilization record lists tests added/changed, defects fixed, repeat/race results, coverage before/after, skipped checks and remaining known issues. Validation docs and Taskfile commands reflect actual commands and host prerequisites. The changelog is updated with actual run results only.

## Open research

- Exact coverage thresholds to enforce after measuring the baseline; choose floors that block regressions without incentivizing test-only gameability.
- Whether race runs are included in `validate:fast` or a separate `validate:race` target depending on CI resource limits.
- How compose probe coverage is represented (scenario IDs in test names/JSON report) while keeping reports readable and credential-free.
- Which existing long-running integration fixtures remain opt-in versus promoted into compose probes based on runtime cost and host availability.

## Alternatives considered

- Enforce a single arbitrary global coverage percentage: rejected because it misses critical boundaries and encourages low-value tests; use baseline plus critical-package floors and scenario matrix.
- Fix flaky tests by increasing timeouts or skipping: rejected because it hides source races/leaks and weakens validation.
- Fold behavior fixes into the stabilization change without review: rejected because material product/security changes require their own reviewed change.
