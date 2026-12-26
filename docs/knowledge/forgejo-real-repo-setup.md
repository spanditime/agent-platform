# Real Forgejo and dedicated test repository setup

Status: provisioning script implemented and verified against disposable
Forgejo 17.0.2 on 2026-12-26. No secrets are printed or stored in the Nix
store.

## Provisioning script

`scripts/provision-forgejo-repo.sh` prepares Forgejo users, a dedicated
`dogfood-test` repository (from `tests/fixtures/dogfood-repo`), branch
protection, webhook, runner registration token and mode-0600 operator files.
It works against a Forgejo 17 host where the `forgejo` CLI and its
work-path/config are available (for example the NixOS example host in
`deploy/nixos/agent-platform-host.nix`).

```bash
FORGEJO_URL=http://127.0.0.1:3000 \
FORGEJO_ADMIN_USER=fixture \
FORGEJO_ADMIN_PASSWORD=... \
FORGEJO_WORK_PATH=/var/lib/forgejo \
FORGEJO_CONFIG=/var/lib/forgejo/custom/conf/app.ini \
WEBHOOK_URL=http://127.0.0.1:8080/v1/events/forgejo \
OUTPUT_DIR=/run/secrets \
bash scripts/provision-forgejo-repo.sh
```

It is idempotent: an existing repository keeps its history, existing
collaborators are updated, branch protection and the webhook are created only
when absent, and fresh service/bot/runner tokens are issued on each run.

Outputs under `OUTPUT_DIR` (0600):

- `forgejo-authorization` — `Basic base64(agent-service:<token>)` for
  `AP_FORGEJO_AUTHORIZATION_FILE`.
- `forgejo-bot-token` — raw Forgejo token for creating the project bot
  credential in the control plane (encrypted at rest by the control plane).
- `forgejo-runner-token.env` — `TOKEN=...` registration token for the NixOS
  `gitea-actions-runner` instance or `act_runner`.
- `forgejo-webhook-secret` — when `WEBHOOK_URL` is set.
- `provision.json` — non-token metadata and the generated reviewer password
  (human login for review/approval).

## Dedicated test repository

`tests/fixtures/dogfood-repo/` contains a minimal managed repository:

- `project.yaml` with the pinned `docker-sandbox` OpenCode/nix-direnv kit
  profile and `git diff --check` pre-commit validation.
- `.agent-platform/agents.yml` and `.agents/roles/developer.yaml` allowing the
  developer role to write `dogfood-result.txt` and protected paths.
- One approved bounded change `01-dogfood-test` with `plan-approval.yaml` and a
  task instructing the agent to create `dogfood-result.txt` containing
  `dogfood-real-repo` and commit it.
- `.forgejo/workflows/ci.yml` (`ci` / job `test`, `runs-on: agent-platform`) so
  the runner reports an independent CI status context for the pushed head.
- The pinned managed-project flake supplying OpenCode and git.

Register the resulting `repositoryUrl` and exact `revision` from
`provision.json` in the control plane, map a coding-capable model, start the
Nix-built worker with `docker-sandbox` profile and signed-in `sbx`, then scan,
dispatch and merge through the human gate.

## Validation

`tests/fixtures/forgejo/provision-dogfood-repo.sh` (in
`task validate:integration`) starts a disposable Forgejo 17.0.2, runs the
provisioning script, and verifies the repository contents, branch protection,
webhook, runner token file permissions, secret redaction and idempotent rerun.
