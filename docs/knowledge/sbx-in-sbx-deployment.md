# Sandbox-in-sandbox deployment harness evidence

Status: harness implemented and exercised on branch `07-dogfood-first-change`,
2026-12-26. The full sibling-microVM shape was not executed in this environment
because sibling sandbox creation requires a signed-in Docker Sandboxes host
daemon; the harness reports that prerequisite explicitly and never claims a
pass. No tokens, keys or authorization headers are recorded here.

## Harness

`scripts/sbx-in-sbx-deployment.sh` (also `task validate:sbx-deployment`):

1. Checks prerequisites: `sbx` CLI + running daemon, Docker + Docker Compose.
2. Probes sibling microVM creation with a disposable `sbx create shell` and
   cleans it up. If creation fails (for example `error: not signed in to
   Docker`), prints `SKIPPED (not run): sibling sandbox creation unavailable:
   ...` and exits 0 unless `--require` (or `AP_SBX_DEPLOYMENT_REQUIRE=1`) is set.
3. When available, runs `tests/fixtures/isolation/sbx-interface.sh` (default-deny
   egress + host-daemon egress policy + bounded create/remove cleanup), then
   `tests/compose/run.sh --with-runner` (Forgejo, Actions runner, PostgreSQL,
   control plane, mock inference, worker and synthetic repository), then
   `scripts/test-postgres.sh` (stale token/fencing, CI refusal, protected-path
   and retry/cancel/cleanup negative paths).

## Verified in this environment (2026-12-26, after operator `sbx login`)

- `sbx diagnose --format json` reported authentication check status `pass`
  (`authenticated`); `sbx policy ls` showed `default-deny-all` and the
  `agent-platform-deepseek` sandbox egress/policy rules.
- `bash tests/fixtures/isolation/sbx-interface.sh` passed: `sbx version
  v0.54.0 4bec4a5ce093466e54b034146965b143d065dc09`, default-deny egress
  present, host-daemon egress policy enabled, bounded sibling create/remove
  cleanup with no leftover sandbox.
- `bash scripts/sbx-in-sbx-deployment.sh --require` passed all three steps:
  1. sbx interface fixture passed;
  2. `tests/compose/run.sh --with-runner` -> `Compose probe suite passed
     (project agent-platform-compose-5929)`, including `probe-runner: Forgejo
     Runner workflow probe passed`; optional n8n/agents profiles skipped;
  3. `scripts/test-postgres.sh` -> all `TestPostgres*` suites passed, coverage
     68.93% (>= 68.33% baseline) covering stale token/fencing, failed CI,
     protected paths, cancellation/retry and cleanup.
- Agent-run side-by-side deployment smoke inside the development sandbox:
  `SBX_STATE_DIR="$PWD/.ap-sbx-state" ./sbx/setup-sbx.sh deployment-test
  --name ap-dogfood-deploy-test` passed: created a side-by-side sandbox with
  project kit `docker.io/sbx/opencode@sha256:3352ff...` (cpus=2, memory=4g,
  workspace host-mounted), preflight verified default-deny and outside
  write/read denial; in-sandbox runtime reported `opencode v2.6.4` and
  `nix (Nix) 2.34.9`; workspace host visibility and read/write verified;
  disposable PostgreSQL migrations, control plane `/healthz` + `/readyz`, and
  pending `docker-sandbox` worker registration (token redacted) verified;
  cleanup removed the sandbox and state.
- Defect found and fixed during the agent-run smoke: with host-daemon
  forwarding from inside the dev sandbox, `/tmp` state paths are not
  host-visible, so the host daemon rejected agent-home/tmp mounts under `/tmp`.
  `sbx/setup-sbx.sh` now supports `SBX_STATE_DIR` (local path) plus
  `SBX_STATE_HOST_DIR` (host-visible path) and handles state-inside-workspace
  preflight; operator docs record the in-sandbox invocation.
- Still not exercised end to end: a worker claim launching a confined sibling
  microVM that runs the pinned OpenCode agent, reaches the control-plane
  inference proxy, publishes through Forgejo, passes independent Actions CI,
  gets human review and merges (06e tasks 2.1/2.2 and 3.1 remain open).

## Earlier pre-sign-in run (2026-12-26)

- `bash scripts/sbx-in-sbx-deployment.sh --check` -> `SKIPPED (not run): sibling
  sandbox creation unavailable: error: not signed in to Docker` (exit 0 without
  `--require`).
- `sbx diagnose --format json` reported authentication check status `fail`,
  message `not signed in`, hint `Run: sbx login`.
- `bash tests/compose/run.sh --with-runner` -> `Compose probe suite passed
  (project agent-platform-compose-19881)`, including `probe-runner: Forgejo
  Runner workflow probe passed`; optional vault/n8n/agents profiles skipped.
- `bash scripts/test-postgres.sh` -> all `TestPostgres*` suites passed; coverage
  gate 68.9% (>= 68.33% baseline).
- `bash scripts/validate-migrations.sh` -> 46 application tables applied.

## Interactive sbx login notification

Because sibling creation requires `sbx login` (Docker device-code flow), the
worker now reports sandbox login health to the control plane
(`POST /v1/workers/{id}/health` after `sbx diagnose --format json` and on
sandbox-launch login errors). The admin console shows a "Worker sandbox login"
setup step and a Workers-panel notice when a worker requires login. An operator
can click **Start interactive sbx login**, which creates a login request
(`POST /v1/workers/{id}/sandbox-login`); the worker polls it, runs
`sbx login`, streams the Docker sign-in URL and one-time code back to the
control plane (`POST /v1/workers/{id}/sandbox-login/{loginId}/update`), and the
console displays the URL/code and polls until `authenticated`, which clears the
requirement.

## Material limitations

- The sibling microVM launch from inside a dev sandbox still requires a
  signed-in host `sbx` daemon (operator runs `sbx login` interactively or
  through the new console flow on the worker host).
- The full sandbox-in-sandbox stack with a real sibling microVM running the
  pinned OpenCode runtime and a real Forgejo Actions runner has not been
  executed end to end in this environment; only the compose stack with runner
  and the harness prerequisite skip were verified here.
- Agent-driven validation inside the deployed environment, evidence capture of
  profile parity/confinement/cleanup for `06e` tasks 2.1-3.2 remain open until a
  signed-in host daemon is available.
