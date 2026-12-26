# First in-use operator runbook

Status: current for the first in-use test on branch `07-dogfood-first-change`
(2026-12-26). It collects the verified commands and known limits; it does not
replace the per-iteration evidence notes.

## 1. Prerequisites

- Enter the pinned dev environment: `nix develop path:.` (Go, Node, PostgreSQL,
  `task`, `yaml`/schema tools).
- For live model runs: network egress to the provider API and a temporary
  provider key stored outside the repository.
- For sandbox-in-sandbox deployment validation: a signed-in host Docker
  Sandboxes daemon (`sbx daemon status` shows `running` and `sbx create shell`
  succeeds) plus Docker Compose.

## 2. Start and bootstrap the control plane

```bash
# Disposable PostgreSQL 17 + migrations (or use your own AP_DATABASE_URL)
for f in migrations/*.up.sql; do psql -X -h "$PGHOST" -p "$PGPORT" -d postgres -v ON_ERROR_STOP=1 -f "$f"; done

export AP_DATABASE_URL="postgresql://localhost/postgres?host=$PGDIR&port=55434"
export AP_LISTEN_ADDR=127.0.0.1:39124
export AP_ADMIN_TOKEN="$(head -c 24 /dev/urandom | base64 -w0)"
export AP_CHATGPT_CREDENTIAL_KEY="$(head -c 32 /dev/urandom | base64 -w0)"
go run ./cmd/control-plane
```

Open `/console` (or `POST /v1/bootstrap`) to create the first administrator,
then generate the credential key and configure providers/models. Keep secrets
out of the repository and logs; the console shows one-time tokens only once.

## 3. Configure provider, model, project and worker

1. Register a provider (`POST /v1/providers` or console) and a catalog model
   (`POST /v1/models`) with required capabilities (`coding`, `tool-use`,
   `structured-output`).
2. Register the project at an exact stable revision (`POST /v1/projects`) with
   `.agent-platform/agents.yml`, roles and `project.yaml` (including the
   `execution.sandbox` kit profile and `execution.maxParallelAgents`).
3. Map the workload model (`PUT /v1/projects/{id}/models/{kind}`).
4. Create a worker (`POST /v1/workers`), start `cmd/agent-worker` with a private
   token file and `AP_EXECUTION_PROFILE`, then activate it only after it
   registers capabilities while pending.

## 4. Drive work through the queue

```bash
# Scan the stable branch and inspect blockers/readiness
curl -fsS -X POST "$AP/v1/projects/$PROJECT/scan" -H "Authorization: Bearer $ADMIN" -H 'Content-Type: application/json' -d '{}'
# Dispatch eligible work (per project, or POST /v1/queue/dispatch for fair cross-project dispatch)
curl -fsS -X POST "$AP/v1/projects/$PROJECT/queue/dispatch" -H "Authorization: Bearer $ADMIN" -H 'Content-Type: application/json' -d '{}'
```

- Publish/review/approve/merge follow the existing human gate (`POST /v1/jobs/{id}/merge` requires
  exact reviewed head, human approval and independent CI).
- Administrators can cancel with `POST /v1/jobs/{id}/cancel` or
  `POST /v1/attempts/{id}/cancel`; stale completions are rejected by fencing.
- Optional n8n feedback is enabled by `AP_N8N_WEBHOOK_URL` (credential-free,
  best-effort; core flow works without it).
- Scheduling quotas/retry policy: `GET/PUT /v1/projects/{id}/scheduling` and
  `GET/PUT /v1/scheduling/global`.

## 5. Validate the real OpenCode + live model path

Put temporary credentials in a git-ignored `test.env`:

```
AP_DEEPSEEK_API_KEY=<temporary key>
AP_DEEPSEEK_BASE_URL=https://api.deepseek.com
AP_DEEPSEEK_MODEL=deepseek-flash
AP_OPENCODE_REASONING_EFFORT=low
```

Then run `bash scripts/test-real-deepseek-worker.sh` (opts into live egress; not
part of `validate:integration`). The hermetic baseline is
`bash scripts/test-deepseek-worker-fixture.sh`.

## 6. Manual development CLI

Create a project-scoped manual credential in the console/API (shown once), save
it to a private file (`chmod 600`), then:

```bash
export AP_SERVER_URL=http://127.0.0.1:39124
export AP_PROJECT_ID=<project>
export AP_MANUAL_CREDENTIAL_FILE=/path/to/private-token
go run ./cmd/agent-platform manual create --revision <40-hex-commit>
go run ./cmd/agent-platform manual ls
go run ./cmd/agent-platform manual inspect <session-id>
go run ./cmd/agent-platform manual resume <session-id>
go run ./cmd/agent-platform manual exec <session-id> -- sh -c 'pwd'
go run ./cmd/agent-platform manual stop <session-id>
```

Manual sessions resolve the project's `execution.sandbox` profile at the exact
revision, broker short-lived inference and feature-branch Git grants, fail
closed when the sandbox backend is unavailable, and never satisfy task or
approval gates. Reuse vs separate manual connections are selected with
`PUT /v1/projects/{id}/manual-connection`.

## 6a. Worker sandbox login (`sbx login`)

If a `docker-sandbox` worker reports that Docker Sandboxes is not signed in:

- The admin console setup checklist shows **Worker sandbox login** as
  `action_required` and the Workers panel lists the worker as
  `SANDBOX LOGIN REQUIRED`.
- Open the console, enter the worker UUID (or pick the worker), click
  **Start interactive sbx login**, and complete the displayed Docker sign-in URL
  with the one-time code. The worker runs `sbx login` and streams status back;
  the requirement clears automatically after `authenticated`.
- The worker probes `sbx diagnose --format json` periodically and on sandbox
  launch failures; the interactive login can also be run directly on the worker
  host with `sbx login`.

## 7. Validation commands and current limits

- Fast checks: `task validate:fast`.
- PostgreSQL/API + queue/retry/manual-session/cancellation suites: `task validate:postgres`.
- Compose stack (Forgejo/runner/control-plane/worker/mock): `bash tests/compose/run.sh --with-runner`.
- Sandbox-in-sandbox harness: `bash scripts/sbx-in-sbx-deployment.sh` (or
  `task validate:sbx-deployment`); it skips with an explicit reason when the
  sibling microVM capability is unavailable and requires `--require` to fail
  instead.
- Known limits at this point:
  - `sbx` sibling creation needs a signed-in host Docker Sandboxes daemon
    (`sbx login`; the console interactive login flow guides the operator).
    With sign-in completed, `sbx-interface.sh`, `scripts/sbx-in-sbx-deployment.sh
    --require` (sbx interface + compose with runner + PostgreSQL negative paths)
    and `sbx/setup-sbx.sh deployment-test` have passed in this branch.
  - Inside a development sandbox using host-daemon forwarding, pass a
    workspace-based `SBX_STATE_DIR` (and `SBX_STATE_HOST_DIR` when the host path
    differs), e.g. `SBX_STATE_DIR="$PWD/.ap-sbx-state"
    ./sbx/setup-sbx.sh deployment-test --name ap-deploy-test`; sandbox `/tmp` is
    not visible to the host daemon.
  - A real worker claim launching a confined sibling microVM through the
    inference proxy, Forgejo publish, independent CI, human review and merge
    (06e tasks 2.1/2.2 and 3.1) and the deployed-environment manual CLI
    validation (06f tasks 4.1/4.2) remain open.
  - OpenCode version skew between the project flake (`2.4.1`) and the host
    sandbox template (`2.6.4`) is still non-blocking.
