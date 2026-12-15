# M1 disposable operator walkthrough

Status: verified local fixture, 2026-12-03. This walkthrough covers only the `disposable-fixture` profile. It does not enable a deployment worker and does not use n8n.

The automated equivalents are `scripts/test-local-startup.sh` (PostgreSQL, control plane, readiness and authentication) and `tests/fixtures/forgejo/m1-runner.sh` (Forgejo, Actions Runner, worker claim, Git broker, PR, CI, review and observed merge). Run them through `task validate:postgres` and `task validate:integration`.

## 1. Enter the pinned environment

```bash
nix develop
task validate:fast
```

`task validate:fast` checks the project contract, OpenSpec changes, JSON contracts, repository hygiene, Go tests and `go vet`. It does not start PostgreSQL or Forgejo.

## 2. Start PostgreSQL and apply migrations

Use a disposable data directory and a non-default port so the fixture cannot touch an installed database.

```bash
fixture_dir="$(mktemp -d /tmp/agent-platform-walkthrough.XXXXXX)"
initdb -D "$fixture_dir/pgdata" --no-instructions --auth=trust
pg_ctl -D "$fixture_dir/pgdata" \
  -o "-c listen_addresses='' -c unix_socket_directories=$fixture_dir -p 55436" \
  -l "$fixture_dir/postgres.log" start
for migration in migrations/*.up.sql; do
  psql -X -h "$fixture_dir" -p 55436 -d postgres \
    -v ON_ERROR_STOP=1 -f "$migration"
done
```

`migrations/000001_bootstrap.up.sql` through the current migration are applied in order. The database is disposable; stop it with `pg_ctl -D "$fixture_dir/pgdata" -m immediate stop` and remove `$fixture_dir` when finished.

## 3. Launch the control plane

Run the API on loopback so the ChatGPT callback, inference proxy and Git broker stay in the supported fixture boundary. n8n and Forgejo are not required for this first startup check.

```bash
export AP_DATABASE_URL="postgresql://localhost/postgres?host=$fixture_dir&port=55436"
export AP_LISTEN_ADDR=127.0.0.1:8080
export AP_ADMIN_TOKEN=fixture-admin
export AP_CHATGPT_KEY_FILE="$fixture_dir/chatgpt-credential.key"
go build -o "$fixture_dir/control-plane" ./cmd/control-plane
"$fixture_dir/control-plane"
```

`AP_CHATGPT_KEY_FILE` must be an absolute path in a private directory. If it is omitted, the settings page can generate a key in an operator-managed private state directory. `AP_CHATGPT_CREDENTIAL_KEY` remains a compatibility path.

The walking-skeleton fixture sets `AP_ADMIN_TOKEN=fixture-admin` as the explicit legacy transition path. For a real installation use the session-based console at `/console` and the first-boot/session flow described in the [admin console note](admin-console.md): create the first administrator on the loopback listener (or with a one-time bootstrap secret remotely), optionally provision `AP_ADMIN_USER`/`AP_ADMIN_PASSWORD` at startup, then manage providers, models, projects, mappings and workers from the authenticated console. `AP_ADMIN_TOKEN` is optional and required only by this legacy fixture path.

## 4. Verify readiness and authentication

```bash
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/readyz
curl -sS -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8080/v1/projects
curl -fsS -H 'Authorization: Bearer fixture-admin' http://127.0.0.1:8080/v1/projects
```

Expected results: `/healthz` returns `{"status":"alive"}`, `/readyz` returns `{"status":"ready"}` only when PostgreSQL is reachable, the unauthenticated admin request returns `401`, and the authenticated request returns `200`. This is how readiness is distinguished from an authentication failure.

## 5. Configure the model connection

Open `http://127.0.0.1:8080/settings/chatgpt` in a local browser or through a local port forward, enter the admin token, and generate the credential-encryption key. The page never displays the saved key. Generate or import the key before connecting an account; a new key cannot replace one protecting an existing connection. After a restart, use the same private key file and the stored connection remains usable.

For a live account, use the page to start ChatGPT browser sign-in. The callback is bound to `127.0.0.1`; a browser on another host needs a local port forward. The live account check is opt-in and was not run by the automated fixture. For a deterministic local provider, register an OpenAI-compatible endpoint instead:

```bash
curl -fsS -H 'Authorization: Bearer fixture-admin' -H 'Content-Type: application/json' \
  -d '{"id":"fixture-provider","baseUrl":"http://127.0.0.1:39125","apiKey":"fixture-provider-key","enabled":true}' \
  http://127.0.0.1:8080/v1/providers
curl -fsS -H 'Authorization: Bearer fixture-admin' -H 'Content-Type: application/json' \
  -d '{"id":"fixture-model","providerId":"fixture-provider","modelSlug":"fixture-coder","enabled":true}' \
  http://127.0.0.1:8080/v1/models
```

Provider keys are encrypted in PostgreSQL and omitted from reads and claims. A task definition carries only `"workloadKind":"development"`; the project mapping selects the model. The mapping is set after the project is registered in the next section.

## 6. Register a project and submit the bootstrap task

Use an exact stable source commit from the managed repository.

```bash
curl -fsS -H 'Authorization: Bearer fixture-admin' -H 'Content-Type: application/json' \
  -d '{"id":"fixture","repositoryUrl":"http://127.0.0.1:3000/fixture/fixture.git","credentialRef":"none","stableBranch":"main","sourceRevision":"<40-character-commit>"}' \
  http://127.0.0.1:8080/v1/projects
curl -fsS -X PUT -H 'Authorization: Bearer fixture-admin' -H 'Content-Type: application/json' \
  -d '{"modelId":"fixture-model"}' \
  http://127.0.0.1:8080/v1/projects/fixture/models/development
curl -fsS -H 'Authorization: Bearer fixture-admin' -H 'Content-Type: application/json' \
  -d '{"id":"delivery","revision":1,"sourceCommit":"<40-character-commit>","bootstrap":true,"definition":{"id":"delivery","revision":1,"projectId":"fixture","scope":"Create agent-result.txt containing agent-produced","workloadKind":"development"}}' \
  http://127.0.0.1:8080/v1/projects/fixture/tasks
```

The task response contains one `jobId`. `bootstrap: true` marks M1 bootstrap submission; it is not the M2 continuous scheduler.

## 7. Create and activate the worker

```bash
curl -fsS -H 'Authorization: Bearer fixture-admin' -H 'Content-Type: application/json' \
  -d '{}' http://127.0.0.1:8080/v1/workers
```

The response contains a generated worker UUID (`id`), state `pending` and the one-time `workerToken`. Write the UUID to `AP_WORKER_ID` and the token to a private `0600` token file. The worker never creates or prints token material.

```bash
go build -o "$fixture_dir/agent-worker" ./cmd/agent-worker
install -m 600 /dev/null "$fixture_dir/worker-token"
printf '%s\n' '<workerToken>' > "$fixture_dir/worker-token"
AP_CONTROL_PLANE_URL=http://127.0.0.1:8080 \
AP_WORKER_ID='<worker-uuid>' \
AP_EXECUTION_PROFILE=disposable-fixture \
AP_WORKER_TOKEN_FILE="$fixture_dir/worker-token" \
"$fixture_dir/agent-worker"
```

While pending or paused the worker registers its validated capabilities through `POST /v1/workers/{worker-uuid}/register`, polls `GET /v1/workers/{worker-uuid}/state` with bounded exponential backoff and jitter, preserves its token file, and issues no claim. Activate it from another shell (or the console) and the worker observes `active` and begins claiming:

```bash
curl -fsS -X POST -H 'Authorization: Bearer fixture-admin' -H 'Content-Type: application/json' \
  -d '{}' http://127.0.0.1:8080/v1/workers/<worker-uuid>/active
```

Only the active worker identity can claim. Heartbeat and completion require the attempt owner and fencing token. Use `POST /v1/workers/{id}/paused`, `POST /v1/workers/{id}/active`, `POST /v1/workers/{id}/rotate` and `POST /v1/workers/{id}/revoked` to pause, resume, rotate or revoke the identity. Rotation invalidates the old token and returns the replacement once; write it to the token file and restart the worker. Revocation clears the token hash so registration, state polling, claims, heartbeat and completion fail.

The previous two-step enrollment flow (`POST /v1/workers/enroll`, `AP_WORKER_ENROLLMENT_TOKEN`, a separate enrollment credential and any join-request/approval channel) is removed. Migration `000006_worker_tokens` carries existing active/paused worker token hashes forward and revokes legacy pending enrollment rows that have no pre-issued token; recreate those pending workers with the UUID/token flow. The worker still accepts `AP_WORKER_CREDENTIAL_FILE` as an alias for `AP_WORKER_TOKEN_FILE` when reading an existing private file.

## 8. Join Forgejo and the Actions Runner

The joined fixture is automated because it must create users, a repository, branch protection, a runner and a provider mock:

```bash
bash tests/fixtures/forgejo/m1-runner.sh
```

It performs the following verified sequence:

- Starts pinned Forgejo 17.0.2 and an Actions Runner on loopback.
- Creates a non-admin Forgejo user `agent-service` and a repository-scoped `write:repository` access token. The token is written to a private file and loaded through `AP_FORGEJO_AUTHORIZATION_FILE`; it is never printed or placed in Git.
- Verifies that the same service identity can clone, fetch, pull and push a feature branch, that it cannot reach site administration, and that a direct push to protected `main` is rejected. It can create PRs through the Forgejo API.
- Sets `AP_FORGEJO_COMMIT_NAME` and `AP_FORGEJO_COMMIT_EMAIL` to the service identity. A local commit is not authenticated by a token, so these fields are set explicitly and checked independently.
- Creates the worker pending, waits until it registers capabilities, verifies it cannot claim before activation, activates it, then claims the task, clones the exact baseline through the control-plane `/v1/git/{attempt}/...` broker, runs project-pinned OpenCode 2.4.1, commits, and pushes `ap-<jobId>`.
- Rejects wrong worker, wrong repository, expired lease and protected-branch broker requests. The worker receives only the attempt grant; the long-lived service token stays in the control plane.

The fixture prints a final redacted `M1 evidence:` line without tokens.

## 9. Publish, observe and reconcile

Publish the exact attempt head; the control plane verifies branch protection, finds or creates one draft PR, and stores the link:

```bash
curl -fsS -H 'Authorization: Bearer fixture-admin' -H 'Content-Type: application/json' \
  -d '{"branch":"ap-<jobId>","headCommit":"<attempt-head>","title":"Fixture PR"}' \
  http://127.0.0.1:8080/v1/jobs/<jobId>/publish
curl -fsS -H 'Authorization: Bearer fixture-admin' \
  http://127.0.0.1:8080/v1/jobs/<jobId>
```

`GET /v1/jobs/{id}` returns the execution and integration state and, after publication, `pullRequestNumber`. The PR URL is `/fixture/fixture/pulls/<pullRequestNumber>` on the Forgejo instance. Repeated publication and a control-plane restart return the same PR number. A wrong head, missing branch protection or unavailable/rotated service token is rejected.

Forgejo Actions supplies independent CI. A human approves the exact head through Forgejo and records that approval through `POST /v1/approvals`. Reconcile before and after merge:

```bash
curl -fsS -X POST -H 'Authorization: Bearer fixture-admin' -H 'Content-Type: application/json' \
  -d '{}' http://127.0.0.1:8080/v1/jobs/<jobId>/reconcile
```

The job must remain undelivered until the merge is observed. Duplicate reconciliation is idempotent, and a merge without matching CI and approval is rejected rather than delivered.

## 10. Stop and clean up

```bash
kill <control-plane-pid>
pg_ctl -D "$fixture_dir/pgdata" -m immediate stop
rm -rf "$fixture_dir"
```

Keep `services.agent-platform.agent-worker.enable = false` for deployment. Production worker transport, isolation and external provider credentials remain outside this verified loopback profile.
