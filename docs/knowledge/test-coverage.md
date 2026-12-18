# Product test coverage and stabilization record

Date: 2026-12-17. Scope: iteration `06c-product-test-coverage-stabilization` (M2, `REQ-STB-001` through `REQ-STB-005`), synced into `openspec/specs/product-test-coverage-stabilization/spec.md` and archived as `openspec/changes/archive/2026-12-18-06c-product-test-coverage-stabilization/` (pending human Git review and merge).

## Commands

| Command | Purpose |
| --- | --- |
| `bash scripts/test-coverage.sh --unit` / `task validate:coverage:unit` | Unit coverage profile, recorded total baseline and critical domain-package floors |
| `bash scripts/test-coverage.sh --postgres` | Disposable PostgreSQL integration coverage profile and control-plane floor |
| `bash scripts/test-coverage.sh --merged` / `task validate:coverage` | Merged unit + PostgreSQL profile, total baseline and critical floors |
| `bash scripts/test-coverage.sh --merged --with-compose` | Merged coverage gate plus full Docker Compose probe run (`--all` profiles) and per-scenario reporting |
| `bash scripts/test-race-repeat.sh` / `task validate:race` | `go test -race ./...`, repeated unit suites (`-count=5`), race-checked PostgreSQL suite and repeated stateful PostgreSQL suites (`-count=3`) |
| `task validate:compose` | Docker Compose probe stack; reports optional Vault, runner, n8n and agent profiles as skipped unless enabled |

Coverage thresholds and recorded baselines live in `scripts/coverage-thresholds.json`; the decision rationale is in [ADR 0010](../decisions/0010-product-test-coverage-gates.md). Compose probe scenarios and their requirement references live in `tests/compose/scenarios.json` and are reported separately from Go line coverage, without printing credentials.

## Recorded baseline (2026-12-17)

Measured with Go 1.27.4, PostgreSQL 17.12, Node 24.22.3, Docker Engine 29.10.2 and Docker Compose v5.8.1 in this sandbox.

| Suite | Total | Statements covered | Gate |
| --- | --- | --- | --- |
| Unit (`go test ./...`) | 18.40% | 1395 / 7578 | Total >= 18.40% |
| PostgreSQL (`TestPostgres*`) | 68.35% | 3449 / 5046 | Total >= 68.35%, `cmd/control-plane` >= 65% |
| Merged unit + PostgreSQL (authoritative) | 60.13% | 4557 / 7578 | Total >= 60.13%, `cmd/control-plane` >= 65% |

Critical-package floors in the merged suite: `internal/domain/agentpolicy` 90% (measured 92.02%), `internal/domain/changequeue` 95% (98.37%), `internal/domain/integration` 95% (100%), `internal/domain/projectbot` 95% (100%), `internal/domain/projectsecret` 95% (100%), `cmd/control-plane` 65% (69.18%).

The unit total is intentionally lower than the merged total because control-plane HTTP/PostgreSQL behavior is exercised by the PostgreSQL suite; the merged gate prevents silent total or critical-package regressions. Packages with no meaningful executable unit statements are reported separately (for example `cmd/environment-worker` placeholder, `internal/worker/workspace` checked by integration fixtures, and `tests/compose/probe` exercised as a containerized protocol probe rather than host unit tests).

## Requirement-to-test coverage matrix

| Implemented capability / requirements | Unit, domain and adapter tests | PostgreSQL / API integration tests | Compose probe scenarios | Explicit gaps / follow-ups |
| --- | --- | --- | --- | --- |
| Admin bootstrap, sessions, CSRF, re-auth, recovery, setup status, console (`REQ-ADM-001`..`007`) | `api_unit_test.go`, `admin_console_integration_test.go`, console asset checks | `TestPostgresAdminConsoleBootstrapAndSessions`, `TestPostgresAdminBootstrapProofs`, `TestPostgresAdminProvisioningAndRecovery`, `TestPostgresAdminSetupStatusAndManagement`, `TestPostgresAdminRedactionAndCollisions`, `TestPostgresAPIAuthorizationValidationAndCredentialLifecycle` | `CORE-HEALTH-MIGRATIONS`, `CORE-ADMIN-SESSION-CSRF` | No live browser automation; HTTP/asset behavior only |
| Worker registration, identity, claims, leases, fencing, revocation (`REQ-WRK-001`..`005`) | `cmd/agent-worker/main_test.go`, `helpers_extra_test.go` | `TestPostgresBootstrapAndFencing`, worker checks in integration tests | `CORE-WORKER-GIT-BROKER` | Long-running worker crash/reconnect remains covered by deterministic unit backoff tests, not a live process crash harness |
| Project registry, tasks, approvals, workflow (`REQ-PRJ-001`..`002`) | `api_unit_test.go` task/policy helpers | `TestPostgresBootstrapAndFencing`, `TestPostgresChangeQueue*`, `TestPostgresObservedIntegrationGate` | `CORE-HEALTH-MIGRATIONS`, `CORE-QUEUE-CONTINUATION`, `PROFILE-N8N-HEALTH` | n8n remains optional and health/settings-only; no live n8n workflow execution |
| Role, model capability and protected-path policy (`REQ-ROL-001`..`007`) | `policy_test.go`, `policy_extra_test.go` (paths, symlinks, authorizations, malformed policy) | `TestPostgresProjectAgentPolicy`, `TestPostgresBootstrapAndFencing` | `CORE-INCOMPATIBLE-MODEL`, `CORE-QUEUE-CONTINUATION` | Docker Sandbox execution and environment provisioning are later iterations (`11`, M5); no live sandbox isolation test |
| Model catalog, providers, encrypted keys (`REQ-ADM-005`, `REQ-ADM-006`, model catalog) | `api_unit_test.go` URL/encryption validation, `api_providers_integration_test.go` | `TestPostgresAPIProviderRouting`, `TestPostgresAPIAuthorizationValidationAndCredentialLifecycle`, `TestPostgresCredentialKeyAllConnections`, `TestPostgresChatGPTKeyWebSetup` | `CORE-PROVIDER-MODEL-SETUP` | Live ChatGPT/DeepSeek accounts remain opt-in and outside automated gates |
| Project bot credentials, scopes, rotation, audit (`REQ-BOT-001`..`006`) | `bot_test.go`, `bot_extra_test.go`, `api_unit_test.go` | `TestPostgresProjectBotLifecycleAndAuthorization`, `TestPostgresProjectBotBrokerBoundary`, bot lifecycle in `TestPostgresAPIAuthorizationValidationAndCredentialLifecycle` | `CORE-BOT-BROKER` | Live Forgejo bot fixture remains opt-in; compose probes use protocol-level Forgejo API assertions |
| Secret broker, local/Vault backends, redaction, grants (`REQ-SEC-001`..`007`, `REQ-ADM-006`) | `secret_test.go`, `secret_extra_test.go`, `vault_test.go`, `vault_extra_test.go`, `secretboundary_test.go`, `secretboundary_extra_test.go` | `TestPostgresSecretBrokerLifecycleAndGrants`, `TestPostgresSecretVaultBackendFailClosed`, secret lifecycle in `TestPostgresAPIAuthorizationValidationAndCredentialLifecycle` | `CORE-SECRET-LOCAL`, `PROFILE-VAULT-SECRETS` | Vault verified only in dev-mode KV v2 on an isolated compose database; no production Vault seal/unseal path |
| Integration gates, CI/approval/head verification, webhooks (`REQ-INT-001`..`002`) | `gate_test.go`, `gate_extra_test.go`, `git_proxy_test.go`, `api_unit_test.go` | `TestPostgresObservedIntegrationGate`, `TestPostgresDuplicateSignedForgejoEvent`, `TestPostgresBootstrapAndFencing`, moved-head/CI checks in queue tests | `CORE-MANUAL-GATE-MERGE`, `PROFILE-RUNNER-CI` | Live Forgejo/Actions runner fixture scripts remain opt-in; compose runner profile verified this pass |
| Change delivery queue, readiness, blockers, continuation (`REQ-QUE-001`..`008`) | `parse_test.go`, `parse_extra_test.go` | `TestPostgresChangeQueueProjectionsReadinessAndIdempotency`, `TestPostgresChangeQueueDeliveryMergeContinuationAndIdempotency`, `TestPostgresChangeQueueFailureStopsWithoutSkipping` | `CORE-QUEUE-CONTINUATION`, `CORE-INCOMPATIBLE-MODEL` | Local bare-Git/other-forge scan adapters are follow-ups; Forgejo contents API is covered |
| Compose harness (`REQ-TST-001`..`006`) | `scripts/check-coverage.mjs` scenario manifest checks | `tests/compose/run.sh` prerequisite/cleanup behavior | All `CORE-*` and `PROFILE-*` scenarios in `tests/compose/scenarios.json` | Compose probes intentionally do not launch OpenCode or a live model |
| Adapters, config, runtime, persistence boundary | `controlplane_extra_test.go`, `adapter_extra_test.go` (Forgejo/OpenCode/Vault), `capability_extra_test.go`, `adapter_test.go` (environments), `open_test.go` | Exercised through Redis/PostgreSQL-free adapters and control-plane integration | `CORE-WORKER-GIT-BROKER` | `internal/worker/workspace` has no direct unit suite and remains covered only through worker fixture/compose flows; environment worker is an explicit fail-closed placeholder |

## Compose scenario reporting

`scripts/check-coverage.mjs --compose-report <file>` maps `tests/compose/scenarios.json` to its probe profile and prints `PASSED`, `SKIPPED` or `FAILED` per scenario separately from Go line coverage. A full run (`--with-compose`, which invokes `tests/compose/run.sh --all`) covers 9 core scenarios plus Vault, runner, n8n and agent smoke profiles (13 scenarios total). A core-only `task validate:compose` run reports optional profiles as skipped.

## Stabilization record

Reproducible defects fixed during this pass, each with a regression test:

- **Broken-symlink workspace escape accepted** (`internal/domain/agentpolicy/guard.go`): `resolveWorkspacePath` treated a dangling symlink as a missing path and returned the path as inside the checkout. It now inspects `Lstat` before descending and fails closed with `path_escape` for broken symlinks. Regression: `TestAuthorizationAndPathEvaluationEdges`.
- **Empty path segments accepted** (`internal/domain/agentpolicy/policy.go`): `NormalizeRepoPath` documented rejecting empty segments but `path.Clean` silently collapsed `cmd//file` and trailing slashes. It now rejects `//` and trailing `/` before cleaning. Regression: `TestNormalizeRepoPathRejectsUnsafePaths`.
- **Test-step directory names dropped uppercase letters** (`cmd/agent-worker/main.go`): sanitizing `Unit Test 1` produced `nit--est-1` because uppercase letters became separators. Uppercase letters are now lowercased before sanitization. Regression: `TestWorkerHelpersAndConfigEdges`.
- **Compose runner profile fixed startup sleep** (`tests/compose/run.sh`): removed the fixed `sleep 2` before `probe-runner`; the probe already uses bounded readiness polling for Forgejo and workflow status. Polling sleeps in probe workers/readiness loops remain bounded retry intervals, not race synchronization.

No material requirement or security-boundary change was found that required a separate OpenSpec proposal; the path-guard fixes tighten behavior already specified by the accepted protected-path contract.

## Validation actually run on 2026-12-17

- `task validate:fast` — passed (includes OpenSpec, contracts, project validation, unit tests, unit coverage gate, vet and protected-path hook).
- `task validate:migrations` — passed (38 application tables).
- `task validate:postgres` — passed (all `TestPostgres*`, PostgreSQL coverage gate 68.35%, `cmd/control-plane` floor 65%).
- `bash scripts/test-coverage.sh --merged --with-compose` — passed: merged coverage 60.13%, `cmd/control-plane` 69.18%, critical domain floors passed, all 13 compose scenarios passed with `core,vault,runner,n8n,agents` profiles.
- `bash scripts/test-race-repeat.sh` — passed: `go test -race ./...`, repeated unit suites (`-count=5`), race-checked PostgreSQL suite, repeated stateful PostgreSQL suites (`-count=3`).
- `go test ./...`, `go vet ./...` included in the targets above.

## Known skips and limitations

- Live OpenCode/DeepSeek/ChatGPT account fixtures and the live Forgejo/Actions runner fixture scripts under `tests/fixtures/` were not run in this pass; compose profiles exercise the boundaries with mock inference and protocol probes. These remain opt-in fixtures with explicit prerequisites.
- `internal/worker/workspace` and `cmd/environment-worker` are not meaningfully covered by host unit tests; the environment worker is a fail-closed placeholder and workspace checkout is exercised by the worker/compose fixtures.
- No live browser automation for the admin console; asset and HTTP behavior are covered.
- Coverage reports are temporary artifacts and are not committed; only thresholds/baselines and this record are committed.
