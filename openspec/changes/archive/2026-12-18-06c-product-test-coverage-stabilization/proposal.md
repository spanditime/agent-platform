# Proposal

## Why

The product now has many implemented surfaces — admin console/session flows, worker token registration and claims, project agent policy and protected paths, model catalog/providers, bot credentials, secret broker, integration gates and the change-delivery queue — with tests accumulated per iteration. There is no single coverage baseline, requirement-to-test traceability, race/repeatability gate or systematic stabilization pass across the combined product. After the compose test harness in `06b-docker-compose-test-harness`, coverage and stability gaps can be measured and closed against real service boundaries rather than guessed from individual fixtures.

## What Changes

- Add deterministic coverage measurement and reporting for Go unit, PostgreSQL and compose-probe suites (merged profile or per-package report) with recorded baseline and configurable critical-package thresholds; prevent silent coverage regressions.
- Maintain a product coverage matrix mapping implemented capabilities/requirements to unit, PostgreSQL, adapter, fixture and compose probe tests, explicitly listing gaps and known skips.
- Add missing tests for unexercised or weakly exercised product surfaces and negative paths: API/auth/session/CSRF/re-auth, claims/leases/fencing, Git and bot brokerage, protected paths/roles/capabilities, provider/model/credential key lifecycle, secret backends/redaction, queue readiness/blockers/continuation, webhooks/reconcile/idempotency and admin console assets/routes.
- Run race, repeat and determinism checks (`go test -race`, repeated runs, ordering/timeouts) and stabilize flaky tests, shared-state leakage, nondeterministic fixtures, leaked resources and unclear failure output.
- Fix defects found during the coverage/stabilization pass in the smallest approved scope, with regression tests and evidence; material behavior or specification changes SHALL be proposed separately rather than hidden inside test refactors.
- Add a documented stabilization record with fixed defects, remaining known limitations/skips, coverage results and repeat-run outcomes, and make the applicable fast/Postgres/compose validation gates enforce the approved thresholds.

This proposal is planning only and depends on `06b-docker-compose-test-harness` for full-stack probe execution. It does not add product features or authorize self-approval.

## Capabilities

### New Capabilities

- `product-test-coverage-stabilization`: measurable test coverage, requirement traceability, race/determinism checks, defect stabilization and evidence-backed validation gates.

### Modified Capabilities

None. Existing capability requirements remain authoritative; tests verify rather than redefine them.

## Impact

Affected areas are Go test files, PostgreSQL/compose probe suites, test helpers/fixtures, `Taskfile.yml`, validation scripts, test coverage/stabilization documentation and small scoped defect fixes discovered by the pass. It requires human Git review because it changes validation gates, thresholds and any defect fixes within protected behavior boundaries. Source targets: `docs/architecture/validation.md`, `docs/governance/policy.yaml` GOV-004/GOV-006/GOV-013, and `docs/product/roadmap.yaml` M2.
