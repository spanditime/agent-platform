# Docker Compose probe stack

Disposable, credential-free test environment for the full platform boundary. It starts PostgreSQL, Forgejo, the control plane, a mock OpenAI-compatible provider, a probe worker and seeded fixture repositories, then runs protocol probes without starting OpenCode, a coding agent or a live model provider.

## Run

```bash
bash tests/compose/run.sh
```

or:

```bash
task validate:compose
```

Optional services are profile-gated and skipped by default (the run reports them as skipped):

```bash
bash tests/compose/run.sh --with-vault
bash tests/compose/run.sh --with-runner
bash tests/compose/run.sh --with-n8n
bash tests/compose/run.sh --with-agents
bash tests/compose/run.sh --all
```

Requirements: Docker Engine with Compose v2 (`docker compose version`). The wrapper checks Docker availability and reports a clear prerequisite error instead of passing when Docker is unavailable. It uses a unique Compose project name and temporary state directory, publishes no host ports (probes share the control-plane loopback network namespace), and removes containers, networks and volumes on exit. On failure it writes sanitized service logs to `/tmp/agent-platform-compose-logs-<project>` (redacting test secret values).

## Services and profiles

- Core: `postgres` (`postgres:17.6-alpine`), `migrate`, `forgejo` (`kleen/forgejo:17.0.2`, verified Forgejo 17.0.2), `forgejo-seed`, `mock-inference`, `control-plane`, `probe-worker`, `probe`.
- `vault`: isolated database `agent_platform_vault`, `vault` (`hashicorp/vault:1.19.0` dev server), `control-plane-vault` with explicit `AP_SECRET_BACKEND=vault`, `mock-inference-vault`, `probe-vault`.
- `runner`: `runner-seed` registers a Forgejo runner, `forgejo-runner` (`kleen/forgejo-runner:12.10.1`), `probe-runner` pushes a branch and waits for the independent Actions workflow status.
- `n8n`: `n8n` (`n8nio/n8n:1.94.1`), `probe-n8n` checks availability and settings.
- `agents`: `agent-worker` and `environment-worker` image definitions. The smoke check verifies the worker binary exists and the environment-worker placeholder still exits with the documented unimplemented status (`78`) without claiming jobs.

## Seeded repositories

`seed.sh` creates deterministic root commits with fixed author/date and no credential material in Git:

- `fixture/managed`: `project.yaml`, developer role, project agent policy, active changes (`01-probe` approved, `02-next` depends on `01-probe`, `03-missing-plan`, `04-blocked-dep`, `05-question` with an unresolved question, `06-protected` with a protected path), archived `00-base`, Forgejo workflow and branch protection.
- `fixture/gate`: same policy/role setup but no active changes, used for the manual worker gate flow so post-merge continuation does not interfere with the queue fixtures.

Fixtures live in `repository/`. The seed creates test-only users (`fixture`, `agent-service`, `human-reviewer`, `project-bot`), tokens, collaborator permissions and branch protections; no production credentials or external accounts are used.

## What the probes cover

- Health/readiness, migrations, setup status, admin bootstrap/sign-in/session/CSRF rejection, console assets.
- Provider/model setup, weak-model incompatible capability blocker, project registration/model mapping.
- Secret local lifecycle (`compose-secret` create/rotate/revoke, metadata redaction, worker agent-runtime grant/redeem/replay denial), plus Vault backend probe in the `vault` profile.
- Probe-worker registration/wait/claim/heartbeat/attempt Git broker push/commit/complete with deterministic result; stale token/heartbeat/fencing and invalid Git grant negative checks.
- Publication, human approval, independent CI status, Forgejo review, branch-protection toggle refusal, merged-head verification, failed-CI and moved-head negative checks, duplicate webhook delivery.
- Change queue scan/readiness/blockers/human resolution/dispatch, queue worker completion, merge continuation to `02-next`, duplicate reconcile idempotency.
- Project bot scoped push grant/request/comment/pull read, cross-project/stable-branch/admin/approval denials, and no self-approval or protected-path bypass by the queue.
- Optional runner workflow, n8n health/settings and worker startup smoke.

The probe binary source is in `probe/`. It builds with the same Go module into the `probe` Docker image; the host does not need Go, Git, psql or Forgejo installed.
