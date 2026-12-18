# ADR 0010: Product test coverage baselines, critical-package floors and stabilization gates

Status: implemented in iteration `06c-product-test-coverage-stabilization`, archived as `openspec/changes/archive/2026-12-18-06c-product-test-coverage-stabilization/` (pending human Git review and merge). Date: 2026-12-17.

## Context

The product accumulated per-iteration unit, PostgreSQL and Docker Compose probe tests without a single measured coverage baseline, requirement-to-test traceability or repeat/race gate. Coverage can also be gamed by enforcing one arbitrary global percentage across packages with very different executable surfaces (for example a fail-closed placeholder versus control-plane handlers).

## Decision

- **Measure, then gate:** record the measured baseline in `scripts/coverage-thresholds.json` and `docs/knowledge/test-coverage.md` before enforcing gates. Do not set a target before measuring.
- **Three suites:** enforce a unit suite (`--unit`, run in `validate:fast`), a PostgreSQL integration suite (`--postgres`, enforced by `task validate:postgres`), and an authoritative merged unit + PostgreSQL suite (`--merged`, run by `task validate:coverage` and `validate:full`). The merged total baseline is 60.13% at introduction; each suite fails when its total drops below its recorded baseline.
- **Critical-package floors:** configure floors only for high-value domain/policy packages and control-plane handlers: `internal/domain/agentpolicy` 90%, `internal/domain/changequeue` 95%, `internal/domain/integration` 95%, `internal/domain/projectbot` 95%, `internal/domain/projectsecret` 95%, and `cmd/control-plane` 65% in the merged/PostgreSQL suites. The failure message names the package, measured percentage and required floor. Packages without meaningful executable statements are reported separately rather than padded.
- **Separate scenario coverage:** compose probes report capability/requirement scenario results from `tests/compose/scenarios.json` independently of Go line coverage; optional profiles are reported as skipped unless run, never as passed. `scripts/test-coverage.sh --with-compose` runs the full compose suite and includes scenario results.
- **Determinism and race gate:** `scripts/test-race-repeat.sh` (`task validate:race`) runs `go test -race ./...`, repeated deterministic unit/adapter suites (`-count=5`), a race-checked PostgreSQL suite and repeated stateful PostgreSQL suites (`-count=3`). Flakes are fixed at source instead of loosening timeouts or globally skipping tests.
- **Defect scope:** reproducible defects found during stabilization are fixed with regression tests in the smallest scope. Material requirement or security-boundary changes require a separate reviewed OpenSpec change rather than being hidden in test refactors.

## Evidence

Measured on 2026-12-17 with Go 1.27.4, PostgreSQL 17.12, Node 24.22.3, Docker Engine 29.10.2 and Compose v5.8.1:

- unit total 18.40% (1395/7578 statements), critical domain floors 92.02%/98.37%/100%/100%/100%;
- PostgreSQL total 68.35% (3449/5046 statements), `cmd/control-plane` 68.35%;
- merged total 60.13% (4557/7578 statements), `cmd/control-plane` 69.18%;
- `task validate:fast`, `task validate:migrations`, `task validate:postgres`, `bash scripts/test-coverage.sh --merged --with-compose` and `bash scripts/test-race-repeat.sh` passed; all 13 compose scenarios passed with `core,vault,runner,n8n,agents` profiles.

## Consequences and limits

- Coverage-only changes below baseline or critical floors fail fast validation, PostgreSQL validation and the merged gate with explicit package/required/measured values.
- Baselines will need deliberate updates with review as new product surfaces add or remove executable statements; `--write-baseline` records a new measured baseline and must be reviewed as a validation-gate change.
- Coverage is evidence, not a replacement for negative-path and security-boundary assertions; the requirement matrix in `docs/knowledge/test-coverage.md` records explicit gaps.
- Live external providers, live Forgejo fixture scripts, browser automation and not-yet-implemented M5 provisioning remain outside host gates and are listed as opt-in or gaps.

## Alternatives considered

- Single arbitrary global percentage: rejected because it misses critical boundaries and encourages low-value tests.
- Gate only total coverage without package floors: rejected because regressions in domain policy packages could be masked by new handler tests.
- Include compose probes in Go line coverage: rejected because probes are protocol-level container tests and scenario coverage is clearer and credential-safe; Go line coverage is reported separately.
- Skip or extend timeouts for flaky tests: rejected because it hides shared-state, ordering and cleanup defects.
