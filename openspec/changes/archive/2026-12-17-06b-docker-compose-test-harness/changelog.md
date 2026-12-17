# Implementation changelog

Records completed work on this change. Planned work remains in `tasks.md`.

## 2026-12-17 — Docker Compose test harness and agent-free probes

- Added `tests/compose/compose.yaml` with pinned services and profiles: PostgreSQL 17.6 + idempotent migration service, Forgejo 17.0.2 + deterministic seed, mock OpenAI-compatible inference, control plane, probe worker/probe, optional Vault 1.19.0 isolated-backend control plane, Forgejo Runner 12.10.1 workflow profile, n8n 1.94.1 health profile and agent/environment worker startup smoke definitions.
- Added `tests/compose/Dockerfile` multi-stage builds for control-plane, agent-worker, environment-worker and the stdlib-only Go probe binary; no host Go/Git/psql/Forgejo tools are required for stack startup/probes.
- Added credential-free fixture repository under `tests/compose/repository/` with project manifest, developer role, project agent policy, approved `01-probe` and dependent `02-next` changes, `03-missing-plan`, `04-blocked-dep`, `05-question`, `06-protected`, archived `00-base`, workflow and task metadata. Seed creates deterministic root commits with fixed author/date for two repositories (`fixture/managed` and `fixture/gate`), test-only users/tokens/collaborators and branch protection; reruns keep identical revisions.
- Added probe binary `tests/compose/probe/` with modes `all`, `worker-daemon`, `mock-inference`, `vault-probe`, `runner-probe`, `n8n-probe`. Probe worker registers/waits/claims/heartbeats, pushes a deterministic commit through the attempt-scoped Git broker, updates queue task checkboxes, completes without OpenCode/agent/model, and verifies agent-runtime secret grant/redeem/replay denial.
- Added core probes for health/readiness/migrations, admin bootstrap/sign-in/session/CSRF rejection, console/assets, provider/model/project setup, incompatible capability blocker, local secret lifecycle/redaction, worker negative fencing/lease/grant checks, manual approval/CI/review/merge gate with failed-CI/branch-protection/self-approval/moved-head negatives, queue scan/readiness/blockers/human resolution/dispatch/merge continuation/duplicate reconcile, bot scoped brokerage, duplicate webhook and incompatible model blocker.
- Added optional profile probes: Vault KV v2 create/rotate/revoke/grant/redeem/replay denial on an isolated database; Forgejo Runner workflow status success; n8n health/settings; agent-worker binary and environment-worker placeholder exit-78 smoke.
- Added `tests/compose/run.sh` + `Taskfile.yml` `validate:compose` entry point with unique project/state directories, no host port publication, no probe Docker socket, bounded readiness waits, optional-profile reporting, failure sanitized log capture (test secrets redacted), log leak scan and guaranteed `down -v --remove-orphans` cleanup. Added `tests/compose/README.md`; updated validation, deployment-packaging, knowledge notes and docs index.

Validation actually run on 2026-12-17 (Docker Engine 29.10.2, Docker Compose v5.8.1, local Go 1.27.4/Node/PostgreSQL 17; `nix`/`task` not installed in this sandbox):

- `go test ./...` — passed (including new compose probe package build).
- `go vet ./...` — passed.
- `bash scripts/test-postgres.sh` — passed all PostgreSQL integration tests.
- `PATH=/tmp/yqbin:$PATH node scripts/validate-project.mjs` (local YAML→JSON shim) — passed.
- `bash tests/compose/run.sh` core and `bash tests/compose/run.sh --all` — passed; optional `--with-vault`, `--with-runner`, `--with-n8n`, `--with-agents` profiles also passed.
- Deterministic seed and seed-idempotent rerun — identical revisions `managed=e461aa910fbdbb0171b69f8b7312e98c866e625a`, `gate=b8536eccbccb6a5da20a98b79267492f7a022711`.
- PostgreSQL/Forgejo compose restart smoke — healthy after restart.
- `docker compose --profile vault --profile runner --profile n8n --profile agents config` — passed.
- `git diff --check` — passed.

Material limitations and skipped checks:

- `task validate:fast`, `task validate:postgres` and `task validate:integration` were not runnable directly because Nix/Taskfile tooling was absent; equivalent Go, PostgreSQL, project-contract and compose commands were run.
- Forgejo image is pinned from Docker Hub mirror `kleen/forgejo:17.0.2` because `codeberg.org` registry returned HTTP 403 in the sandbox; runtime version verified as Forgejo 17.0.2. Review should pin an approved official image digest if required.
- Existing live Forgejo/runner fixtures and live OpenCode/DeepSeek/real agent execution were not run in this iteration; compose probes intentionally use mock inference and protocol probes instead of an agent/model. Existing opt-in fixtures remain for those integrations.
- Forgejo Runner is verified in host-label mode only; Vault is dev-mode KV v2 only; n8n is health/settings only; admin console is HTTP/asset tested without live browser automation.
- Image pins/behavior need independent verification on CI hosts and human Git review before sync/archive.

## 2026-12-17 — Spec sync and archive

- Synced the six `compose-test-harness` requirements (`REQ-TST-001` through `REQ-TST-006`) into `openspec/specs/compose-test-harness/spec.md`.
- Archived as `openspec/changes/archive/2026-12-17-06b-docker-compose-test-harness/` and updated roadmap and evidence links. Human Git review and merge of branch `06b-docker-compose-test-harness` remain required.
