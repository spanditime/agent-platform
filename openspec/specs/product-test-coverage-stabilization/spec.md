# product-test-coverage-stabilization Specification

## Purpose

Establish measurable product test coverage, requirement-to-test traceability, deterministic and race-checked test execution, and an evidence-backed stabilization pass without weakening validation or hiding behavior changes.

## Requirements

### Requirement: REQ-STB-001 Measurable coverage baseline and gates
The repository SHALL collect and report Go line coverage and compose probe scenario coverage, record a measured baseline and skip list, and fail validation when coverage drops below the recorded baseline or configured critical-package thresholds. [Source: user request for product test coverage and stabilization; `docs/architecture/validation.md`; newly proposed.]

#### Scenario: Coverage report generated
- **WHEN** the coverage validation target runs
- **THEN** it produces per-package and total Go coverage plus compose scenario results and records the committed baseline comparison

#### Scenario: Coverage regression
- **WHEN** a change lowers a critical package or total coverage below the configured threshold/baseline
- **THEN** the validation target fails with the affected package and measured versus required values

### Requirement: REQ-STB-002 Requirement-to-test coverage matrix
The repository SHALL maintain a coverage matrix mapping implemented capabilities and requirements to unit, adapter, PostgreSQL and compose probe tests, with explicit gaps, known skips and follow-up items rather than implicit omissions. [Source: `docs/governance/policy.yaml` GOV-009; user request for product test coverage; newly proposed.]

#### Scenario: Implemented capability listed
- **WHEN** an implemented capability or requirement is reviewed in the matrix
- **THEN** its covering test levels are listed and unverified boundaries are marked as gaps with reasons

#### Scenario: New product surface
- **WHEN** a new API or domain behavior is implemented during stabilization
- **THEN** the matrix is updated with its tests or explicit gap before handoff

### Requirement: REQ-STB-003 Deterministic and race-checked validation
The validation suite SHALL exercise stateful logic with race detection where supported and repeated runs to detect shared-state, ordering, timing and resource-cleanup flakes. Tests SHALL use bounded readiness/condition polling and isolated fixtures instead of unbounded sleeps or shared mutable setup. [Source: `docs/architecture/validation.md`; user request for stabilization; newly proposed.]

#### Scenario: Race detected
- **WHEN** a race detector run fails in product code or test helpers
- **THEN** validation fails and reports the race for fixing rather than disabling the check

#### Scenario: Repeated run
- **WHEN** targeted stateful suites and compose probes are run repeatedly
- **THEN** they produce identical pass/fail results without leftover state, leaked resources or port/volume conflicts

### Requirement: REQ-STB-004 Stabilization and regression fixes
The stabilization pass SHALL fix reproducible test flakes and product defects discovered by coverage/compose work in the smallest approved scope with regression tests. Material behavior or security changes SHALL be proposed in a separate reviewed OpenSpec change rather than smuggled into test refactors. [Source: `docs/governance/policy.yaml` GOV-004/GOV-007; user request for stabilization; newly proposed.]

#### Scenario: Reproducible defect fixed
- **WHEN** a defect is reproduced by a failing or added test
- **THEN** the fix includes a regression test, is documented in the changelog, and does not weaken protected checks or approval boundaries

#### Scenario: Material scope change found
- **WHEN** stabilization reveals a required behavior or security-boundary change
- **THEN** it is escalated as a separate proposal/decision and is not silently implemented under test-only work

### Requirement: REQ-STB-005 Evidence-backed validation reporting
Each stabilization run SHALL record actual commands run, coverage before/after, race/repeat results, fixed defects, skipped checks and remaining known limitations in the change changelog and knowledge documentation, and SHALL NOT report unrun or skipped suites as passed. [Source: `docs/governance/policy.yaml` GOV-015; `docs/architecture/validation.md`; newly proposed.]

#### Scenario: Validation summary
- **WHEN** the coverage/stabilization change is handed off for review
- **THEN** its changelog lists the actual commands, measured results, fixed defects, skipped checks with reasons and remaining risks

#### Scenario: Unavailable dependency
- **WHEN** a required host service or Docker runtime is unavailable
- **THEN** the report marks that suite as skipped or failed with the prerequisite named rather than claiming success
