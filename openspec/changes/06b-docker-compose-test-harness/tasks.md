# Tasks

## 1. Compose stack and service definitions

- [ ] 1.1 Define `tests/compose/compose.yaml` with profiles for PostgreSQL 17 + migrations, Forgejo + seed, mock inference, control plane, probe worker, and optional Forgejo runner, Vault fixture, n8n, agent-worker and environment-worker definitions. Pin versions and record interface evidence; keep optional services profile-gated.
- [ ] 1.2 Add healthchecks, readiness dependencies, bounded startup timeouts, loopback-safe port publishing, disposable volumes/networks and failure log collection/cleanup scripts.
- [ ] 1.3 Add container build definitions for control-plane and probe-worker (and optional worker services) using repository binaries; verify `docker compose config` and clean start/stop/restart behavior.

## 2. Test repository and fixtures

- [ ] 2.1 Add a credential-free managed test repository fixture tree under `tests/compose/repository/` with `project.yaml`, `.agents/roles/developer.yaml`, `.agent-platform/agents.yml`, approved active change with `plan-approval.yaml` and task metadata, archived/dependent/blocked changes, probe workflow and probe edit script.
- [ ] 2.2 Implement deterministic Forgejo seed initialization (users, repository, branch protection, service/reviewer/bot credentials, fixed revisions) and an idempotent rerun path.
- [ ] 2.3 Add compose probe fixtures for complete change, missing plan, blocked dependency, incompatible model, duplicate webhook and post-merge continuation; keep no real secrets or external endpoints in Git.

## 3. Probe-only integration tests

- [ ] 3.1 Add probe worker/driver speaking worker registration, claim, heartbeat, Git broker push, publish result and completion without OpenCode, agent or model execution; prove negative fencing/lease/scope cases.
- [ ] 3.2 Add core probes for service health/readiness, migrations, bootstrap/session/CSRF, model/provider setup, project registration/model mapping and admin console/API read surfaces.
- [ ] 3.3 Add probes for Forgejo publication, independent CI/status observation, human approval/merge gate, branch-protection/moved-head/failed-CI/self-approval negative cases and duplicate webhook/reconcile idempotency.
- [ ] 3.4 Add probes for change queue scan/readiness/blockers/human resolution/dispatch/continuation, project bot scoped brokerage and local/Vault secret create/rotate/revoke/grant/redeem/redaction.
- [ ] 3.5 Add optional-profile probes for Forgejo Runner workflow, n8n configuration/webhook check and agent/environment worker definition/startup smoke without claiming real jobs; core probes must pass when optional profiles are off.

## 4. Entry point, evidence and handoff

- [ ] 4.1 Add `task validate:compose` wrapper (and optionally wire into `validate:integration`/`validate:full` when Docker is available) that starts the stack, runs probes, reports skipped optional profiles and cleans up deterministically.
- [ ] 4.2 Add `tests/compose/README.md` and update `docs/architecture/validation.md`, `docs/architecture/deployment-packaging.md` and `docs/knowledge/` with verified image pins, commands, coverage and skipped-host limitations. Update `changelog.md` with actual results.
- [ ] 4.3 Run `go test ./...`, `task validate:fast`, `task validate:postgres`, `task validate:compose` (or documented equivalents) and record actual results and material limitations.

## Workflow follow-up

- Obtain human Git review of the compose service boundary, probe authorization model, seeded test repository and image/tool pins before implementation.
- After implementation, independent validation and human review, sync accepted behavior and archive this change with its changelog.
