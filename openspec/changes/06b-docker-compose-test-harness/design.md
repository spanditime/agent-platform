# Design

## Context

The repository has Go control-plane, agent-worker and placeholder environment-worker binaries; PostgreSQL migrations; a Forgejo REST/Git adapter; a model-provider catalog with an OpenAI-compatible endpoint path; a secret broker with local and Vault KV v2 backends; project bots; and a stable-branch change-delivery queue. Existing fixtures start subsets of these with local processes and host tooling. This iteration creates one Docker Compose test environment and probe-only tests that do not execute a coding agent or call a real model.

## Compose topology

`tests/compose/compose.yaml` defines profiles so the probe suite can start the complete test stack while tests remain explicit about optional services:

- **Core test profile (default):** `postgres` (PostgreSQL 17), `migrate` one-shot applying `migrations/*.up.sql`, `forgejo` (pinned test version matching existing fixture evidence, verified during implementation), `forgejo-seed` one-shot creating the fixture users/repository/credentials, `mock-inference` (deterministic OpenAI-compatible response fixture), `control-plane` (built from `./cmd/control-plane`), and `probe-worker` (test probe speaking the worker HTTP protocol; never invokes OpenCode).
- **Optional/supporting profiles:** `forgejo-runner` + `forgejo-runner-config` for independent CI probe workflow, `vault` (Vault-compatible KV v2 fixture or dev server, pinned and verified) for explicit `AP_SECRET_BACKEND=vault` probes, `n8n` for optional workflow health/webhook checks, and `agent-worker`/`environment-worker` service definitions for configuration and packaging-parity smoke checks. The default probe suite does not require a live agent runtime or model account; real agent services are not activated to claim jobs, and `environment-worker` remains an explicit unimplemented placeholder unless its M5 implementation exists.
- **Network and ports:** an internal compose network for service-to-service traffic; host port publishing only on loopback ephemeral ports for probes, or probes run inside the compose network. Probes never receive a host Docker socket. Forgejo and control-plane state live in named disposable volumes removed by cleanup.

All images and binaries are pinned to versions already verified in repository evidence where possible. Any image/tag or runner behavior not yet verified is a task-level interface check with dated evidence; unverified pins fail closed or remain behind an optional profile.

## Seeded test repository

`fixture/seed` (or compose one-shot service using existing shell/Node fixtures) creates a deterministic repository, for example `fixture/managed`, from `tests/compose/repository/`:

- `project.yaml` with `openspec/changes` knowledge path, concurrency cap and disposable-fixture execution profile metadata.
- `.agents/roles/developer.yaml` and `.agent-platform/agents.yml` matching the project agent policy contract.
- Active numbered OpenSpec changes: one complete human-approved change with a remaining task and metadata (`dependsOn`, `conflictKeys`, `acceptance`), and a dependent change; plus an archived change and an intentionally blocked fixture change in a separate seed branch/revision for blocker tests.
- Probe workflow/branch text and a small file-editing script usable by the probe worker; no live model credentials or secrets.
- A fixed initial commit and second migrated revision for queue continuation tests.

Seeded Forgejo objects include a non-admin service user with repository admin permission for branch protection inspection, a human reviewer account for approval probes, a dedicated bot user for bot-credential probes, and branch protection requiring one approval plus the configured CI context.

## Probe drivers

Probes are compiled Go tests (or a Go probe binary invoked by the test suite) under `tests/compose/` using the real HTTP APIs and Git smart HTTP endpoints:

- `probe-worker` acts as the worker: registers with a pre-issued token, waits for activation, claims a job, sends heartbeats, modifies a fixture file on a temporary clone, pushes through the attempt-scoped `/v1/git/...` grant, and completes with deterministic result JSON. It validates lease/fencing behavior and never invokes a model, OpenCode or an agent prompt.
- CI/review/merge probes post Forgejo statuses and reviews, create human API approvals through the admin session/CSRF route, exercise the exact-head gate, merge/observe merge, duplicate webhook delivery, and reject self-approval, moved head, failed CI and unverified protection.
- Queue probes scan a fixed stable revision, inspect readiness/blockers, resolve a blocker as human, dispatch through the existing task/job path, use the probe worker to complete/publish/merge, then verify rescan and next-change dispatch.
- Secret probes create/rotate/revoke local and Vault-backed secrets, redeem grants through the documented boundary and verify values never appear in responses/logs/audit; bot probes exercise scoped Forgejo requests without human approval authority.
- Optional profile probes check n8n health/config and Forgejo runner workflow status without making the core suite depend on them.

Probes will be organized by capability and run sequentially or isolated per test, with explicit timeouts and cleanup. They must not assume host `go`, `git`, `psql` or `forgejo` binaries; the compose runtime supplies required tools/images.

## Lifecycle, isolation and recovery

- Use a unique compose project name per run and loopback ports, with `docker compose up --wait`/health checks bounded by timeout.
- Each run starts from empty disposable volumes or a unique volume suffix; teardown uses `docker compose down -v --remove-orphans` even on failure.
- On failure, collect `docker compose ps`, service logs and probe output into a temporary artifact directory without credentials; redact test secrets.
- Rerunning the same compose invocation is idempotent: migrations apply once, seed detects an existing repository or reinitializes disposable state, and probes use unique event IDs plus duplicate replay cases.
- Core suite works with optional profiles absent; services that are down produce clear skip/failure reasons, never silent success.

## Open research

- Confirm pinned container image references for Forgejo 17.0.2-compatible test behavior, Forgejo Runner, PostgreSQL 17, node/n8n and a Vault-compatible fixture; build local images if an upstream image cannot be verified.
- Confirm Forgejo container Git HTTP/API behavior and whether Forgejo Runner runs in Docker-in-Docker or host runner mode in the intended validation hosts; keep runner probes optional until verified.
- Decide whether probes run as a compose service or as a Go test binary on the host connecting to published loopback ports; default to the simplest deterministic path and document host prerequisites.
- Decide final test repository seed format (checked-in tree plus seed script versus generated git bundle) while keeping fixtures human-readable and credential-free.

## Alternatives considered

- Keep extending per-feature shell fixtures: rejected because they require host toolchains and cannot validate the combined service boundary.
- Run the real OpenCode worker/model in compose: rejected for this iteration because tests must be deterministic, offline and credential-free; probe drivers cover protocol and side-effect boundaries, while real agent execution stays in existing opt-in fixtures.
- Use Kubernetes/Helm for test orchestration: rejected as unnecessary deployment complexity; Compose is the local disposable test harness.
