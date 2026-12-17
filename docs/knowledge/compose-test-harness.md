# Docker Compose test harness evidence

Status: implemented on branch `06b-docker-compose-test-harness`, synced into `openspec/specs/compose-test-harness/spec.md` and archived as `openspec/changes/archive/2026-12-17-06b-docker-compose-test-harness/`, 2026-12-17. Human Git review and merge remain required.

## Verified service pins (Docker Engine 29.10.2, Docker Compose v5.8.1, 2026-12-17)

The sandbox could pull Docker Hub images; `codeberg.org/forgejo/forgejo` returned HTTP 403 policy denial, so the Forgejo image is pinned from the Docker Hub mirror `kleen/forgejo:17.0.2` (described as an unmodified copy of the official registry image) and its runtime `/api/v1/version` and `forgejo --version` were verified as `17.0.2` / `17.0.2+gitea-1.22.0`.

| Service | Pin | Verified digest/version |
| --- | --- | --- |
| PostgreSQL + migrations | `postgres:17.6-alpine` | digest `sha256:ef257d85f76e48da1c64832459b59fcaba1a4dac97bf5d7450c77753542eee94`; server 17.6 |
| Forgejo | `kleen/forgejo:17.0.2` | digest `sha256:39362ab93a94c0c9b8b330d2a877ddbb3f02fa8c0cba1b8d686d437b39f36a04`; binary reports `forgejo version 17.0.2+gitea-1.22.0` |
| Go build/control plane/probe | `golang:1.27.4-bookworm`, `alpine:3.20.3` | digests `sha256:ce59b41415e2524ae99926fe1f37ce48ba8c194dcbd2a56a65436cdcefa2bd34`, `sha256:1e42bbe2508154c9126d48c2a8a75420c3544343bf86fd041fb7527e017a4b4a` |
| Forgejo Runner (optional) | `kleen/forgejo-runner:12.10.1` | digest `sha256:3d49075f9115054ae2485d8cea2819296a904dfd4f00017285168028615d8533`; `forgejo-runner version v12.10.1` |
| Vault (optional) | `hashicorp/vault:1.19.0` | digest `sha256:bbb7f98dc67d9ebdda1256de288df1cb9a5450990e48338043690bee3b332c90`; dev server with KV v2 |
| n8n (optional) | `n8nio/n8n:1.94.1` | digest `sha256:0503582053287cdde054f1fc6b67baea147bdaeba6fd69a687fe2f5149ef8c80` |

## Verified behavior

`tests/compose/run.sh` (also `task validate:compose`) starts the core stack, runs `probe` as a container sharing the control-plane loopback namespace, reports skipped optional profiles, scans compose logs for leaked test secret values, and tears down containers, networks and volumes. It publishes no host ports, mounts no Docker socket into probes, uses a unique compose project/state directory, bounds readiness waits with `--wait-timeout`, and saves sanitized logs only on failure.

- Core probe passed (run repeatedly across fresh projects, including after deterministic-seed changes):
  - health/readiness, migrations, setup-status complete, admin bootstrap/sign-in/session, missing-CSRF `403 csrf_required`, console assets including queue panel, credential key status;
  - provider/model setup with mock inference, capability-incompatible model blocker, project registration and mappings;
  - secret create/rotate/revoke, metadata-only responses, worker agent-runtime grant/redeem once with replay `409`, redaction of secret values from responses/logs;
  - probe-worker register/wait/activate/claim/heartbeat/Git broker push/commit/complete without OpenCode or model invocation; wrong worker token `401`, cross-worker state `403`, stale heartbeat/fencing `409`, invalid Git grant `403`;
  - manual gate job publication, merge-before-approval `409 integration_not_approved`, worker self-approval `401`, failed-CI rejection, branch-protection toggle `409 forgejo_protection_unverified`, Forgejo review + human API approval + independent CI success + merge to `fixture/gate`, merged file content verification;
  - change queue scan on `fixture/managed` (six active changes, archive excluded), readiness/blockers (missing artifact, plan-unapproved, dependency-not-delivered, unresolved-question, policy-denied), human blocker resolution + rescan unblocks question change, queue dispatch to `01-probe`, worker completion updating task checkbox and result, publish/approve/merge, continuation dispatch to `02-next`, duplicate reconcile no duplicate job;
  - moved-head job: approved exact head, then new branch commit via Forgejo contents API -> reconcile `reconciling` and merge `409`;
  - project bot scoped push grant/request/comment/pull read, cross-project/stable-branch/admin/route/approval denials;
  - duplicate signed Forgejo webhook `201 recorded` then `200 duplicate`; incompatible-model scan blocker.
- Optional `--with-vault` passed: isolated Vault database/control plane with explicit `AP_SECRET_BACKEND=vault`, local Vault KV v2 create/rotate/list metadata (no value leakage), test-step grant/redeem v2, replay `409`, revoke-v2 grant denial `403 secret_unavailable`, rotate-v3 grant/redeem.
- Optional `--with-runner` passed: registered Forgejo Runner 12.10.1 ran the seeded `ci` workflow for a pushed probe branch; `probe-runner` observed a successful Forgejo status context.
- Optional `--with-n8n` passed: `n8n` healthy at `/healthz` and `/rest/settings` reachable.
- Optional `--with-agents` passed: `agent-worker` image contains `/agent-worker`; `environment-worker` placeholder exits `78` with `environment worker unavailable` without claiming jobs.
- `--all` passed with all profiles together.
- Deterministic seed: two fresh runs produced identical root revisions (`managed=e461aa910fbdbb0171b69f8b7312e98c866e625a`, `gate=b8536eccbccb6a5da20a98b79267492f7a022711`); rerunning `forgejo-seed` twice against the same stack kept identical revisions and succeeded.
- Restart smoke: `docker compose restart` of PostgreSQL and Forgejo followed by health waits returned both healthy; repeated full wrapper runs verified clean start/stop/up with no leftover containers or volumes.
- `docker compose --profile vault --profile runner --profile n8n --profile agents config` passed.
- Final `bash tests/compose/run.sh --all` passed with all optional profiles (records in `/tmp/final-compose.log` during implementation; no secret values in logs).
- After runs, no compose containers or volumes remained.

## Material limitations and skipped checks

- The Forgejo image pin uses the `kleen/forgejo` mirror because `codeberg.org` registry access was blocked in the sandbox; production/CI hosts should pin an approved official image digest after review.
- The probe suite never exercises OpenCode, a live coding agent, real model inference or an external account. Existing opt-in integration fixtures remain the evidence for those interfaces.
- Forgejo Runner is exercised in host-label mode (`fixture:host`) inside the runner container; Docker-in-Docker/Docker socket runner jobs were not exercised.
- Vault is a dev-mode KV v2 server; a production Vault cluster/TLS/HA remains unverified.
- n8n is probed for health/settings only; optional workflow execution/Telegram remains unverified in compose.
- The admin console is tested via HTTP/assets, not live browser automation.
- Host `task` and Nix were unavailable in this sandbox; equivalent shell/Go/Node commands were run and recorded in the change changelog.
