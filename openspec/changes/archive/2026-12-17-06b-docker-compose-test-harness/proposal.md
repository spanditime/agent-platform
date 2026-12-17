# Proposal

## Why

Current PostgreSQL, Forgejo, worker and secret fixtures each assemble ad-hoc local processes and disposable directories. They depend on host-installed tools, overlap only partially, and cannot exercise the complete product boundary together. There is no single reproducible test stack that starts every service, seeds a managed test repository, and verifies API, worker, Git, CI, review, queue, bot and secret flows without running an actual coding agent or live model provider.

## What Changes

- Add a versioned Docker Compose test stack under `tests/compose/` that defines all platform services and dependencies: PostgreSQL 17 with migrations, Forgejo, Forgejo Actions Runner, control plane, agent-worker image/service definition, environment-worker placeholder definition, optional n8n, Vault-compatible secret backend fixture, mock OpenAI-compatible provider and a probe worker.
- Add a deterministic seed service that creates a managed test repository in Forgejo from fixtures: `project.yaml`, `.agent-platform/agents.yml`, role declarations, OpenSpec active/archived changes including a human-approved plan marker, task metadata, CI workflow and probe scripts. Seeded content contains no real credentials.
- Add probe drivers that speak the product protocols instead of running an agent: the probe worker registers/waits/claims/heartbeats/completes deterministic attempts and uses the attempt-scoped Git broker; CI/status, review and merge observers post probe results through Forgejo; secret and bot probes use real control-plane APIs with test-only values. No OpenCode, model inference, live Forgejo runner workload or external account is required for the probe suite.
- Add a compose integration test suite covering service health/readiness, migrations, admin bootstrap/session/CSRF, project/model setup, worker claim/fencing, publication/CI/review/merge boundaries, change-queue scan/dispatch/continuation, blockers, bot brokerage, secret local/Vault grants and webhook idempotency.
- Add compose profiles and isolation rules: deterministic project name/ports, loopback-only bindings for required fixtures, no host Docker socket in probes, disposable volumes/networks, readiness timeouts, log capture on failure, idempotent reruns and deterministic cleanup. Core probes MUST pass with optional n8n/Vault/runner profiles disabled.
- Add a single Taskfile entry point (`validate:compose`) and documentation/evidence note. The compose stack is test-only; it does not change production deployment config or weaken protected-path, approval or secret boundaries.

This proposal is planning only. Implementation will reuse existing product APIs and fixtures where proven and must verify container image pins and Forgejo runner behavior before relying on them.

## Capabilities

### New Capabilities

- `compose-test-harness`: complete Docker Compose service stack, seeded managed test repository, agent-free probe drivers and deterministic integration tests.

### Modified Capabilities

None. Existing integration-gates, worker-management, admin-console, project-bot-credentials, secret-broker and change-delivery-queue behavior remains authoritative; the harness composes and probes it.

## Impact

Affected areas are `tests/compose/`, fixture seed assets, test probes, `Taskfile.yml`, validation documentation and knowledge/evidence notes. It requires human Git review because it introduces a reproducible test environment and probe execution boundary. Source targets: `docs/architecture/validation.md`, `docs/architecture/deployment-packaging.md`, `docs/architecture/components.md`, `docs/product/roadmap.yaml` M2, and `docs/governance/policy.yaml` GOV-004/GOV-013.
