# NixOS deployment and external infrastructure runbook

Status: verified module evaluation/packaging on 2026-12-26.
`nix flake check path:.` passed after fixing the stale Go `vendorHash` and
adding `git` as a Go test input in `nix/packages/control-plane.nix` and
`nix/packages/agent-worker.nix`. No real minimal host boot was performed in
this environment.

## NixOS modules

Expose via the repository flake:

```nix
{
  imports = [
    (builtins.getFlake "path:/path/to/agent-platform").nixosModules.control-plane
    (builtins.getFlake "path:/path/to/agent-platform").nixosModules.agent-worker
  ];

  services.agent-platform.control-plane = {
    enable = true;
    listenAddress = "127.0.0.1:8080";
    environmentFile = "/run/secrets/agent-platform-control-plane.env";
  };

  services.agent-platform.agent-worker = {
    enable = true;
    controlPlaneURL = "http://127.0.0.1:8080";
    executionProfile = "docker-sandbox";
    # Optional when docker-sbx is supplied explicitly; the host otherwise
    # provides `sbx` and a reachable sandboxd daemon.
    # sandboxPackage = pkgs.docker-sbx;
    # sandboxDaemon = "tcp://host.docker.internal:2375";
    environmentFile = "/run/secrets/agent-platform-agent-worker.env";
  };
}
```

Both modules run as `DynamicUser` systemd services with `ProtectSystem=strict`,
`ProtectHome=true`, `PrivateTmp=true`, `NoNewPrivileges=true` and private
`StateDirectory` (`/var/lib/agent-platform-control-plane` and
`/var/lib/agent-platform-agent-worker`).

### Control-plane environment file (`0600`, root/operator-owned)

```
AP_DATABASE_URL=postgresql://agent_platform:...@127.0.0.1:5432/agent_platform?sslmode=require
AP_LISTEN_ADDR=127.0.0.1:8080
# Optional first boot:
AP_ADMIN_USER=admin
AP_ADMIN_PASSWORD=...
AP_BOOTSTRAP_SECRET_FILE=/run/secrets/bootstrap-secret
# Forgejo publication / independent CI:
AP_FORGEJO_URL=https://forgejo.example.invalid
AP_FORGEJO_AUTHORIZATION_FILE=/run/secrets/forgejo-authorization
AP_FORGEJO_CI_ACTOR=ci-bot
AP_FORGEJO_CI_CONTEXT=ci/test
AP_FORGEJO_COMMIT_NAME=Agent Platform Service
AP_FORGEJO_COMMIT_EMAIL=agent-service@example.invalid
AP_FORGEJO_WEBHOOK_SECRET=...
# Optional:
# AP_N8N_WEBHOOK_URL=https://n8n.example.invalid/webhook
# AP_CHATGPT_CREDENTIAL_KEY=<base64 32 bytes>  # or configure via console key file
# AP_SECRET_BACKEND=vault AP_VAULT_ADDR=... AP_VAULT_TOKEN_FILE=...
```

Keep all credential values distinct (the control plane rejects purpose
collisions). Prefer `*_FILE` environment references over inline secrets.

### Worker environment file and token

```
AP_WORKER_ID=<worker uuid created via POST /v1/workers>
```

Place the one-time worker token in
`/var/lib/agent-platform-agent-worker/worker-token` with mode `0600` and
owner matching the service `DynamicUser` (or the configured user). The worker
registering while `pending` waits for administrator activation and claims only
after activation. Report that the host requires `sbx login` when the worker's
`docker-sandbox` profile cannot launch sibling microVMs (see below).

## Interactive `sbx login`

The worker probe runs `sbx diagnose --format json`. When the `authentication`
check fails (`not signed in`, hint `Run: sbx login`), the worker reports
`sandboxLoginRequired=true` via `POST /v1/workers/{id}/health`. The admin
console setup checklist shows **Worker sandbox login** as `action_required`
and the Workers panel lists the worker as `SANDBOX LOGIN REQUIRED`.

In the console, click **Start interactive sbx login** (or call
`POST /v1/workers/{id}/sandbox-login`). The worker polls the login request,
runs `sbx login`, streams the Docker device sign-in URL and one-time code via
`POST /v1/workers/{id}/sandbox-login/{loginId}/update`, and the console
displays them and polls until `authenticated`. Authentication clears the
worker requirement and completes the setup step. The same flow can be run
directly on the worker host with `sbx login`.

## External Forgejo / Actions runner provisioning

These are provisioned outside this repository; record the operator steps:

1. Create the Forgejo organization/repository and a service user for the
   platform (`AP_FORGEJO_AUTHORIZATION` token with repository read/write and
   pull-request/status permissions). Store the token in a `0600` file.
2. Enable branch protection on the stable branch (`main`): require pull
   request review, at least one approval, status check context matching
   `AP_FORGEJO_CI_CONTEXT`, and disallow admin bypass (`ApplyToAdmins: true`)
   so the control plane's merge gate observes real protection.
3. Register a Forgejo Actions runner for the repository and confirm a test
   workflow reports the expected status context under the actor matching
   `AP_FORGEJO_CI_ACTOR` (or the independent runner provenance).
4. Configure Forgejo webhook delivery to `POST /v1/events/forgejo` with
   `X-Forgejo-Delivery` and HMAC signature using `AP_FORGEJO_WEBHOOK_SECRET`.
5. Create the project bot user/API key (console or `POST /v1/bots`) with
   request/branch-push/comment scopes only; verify it cannot approve or merge.
6. Provision credentials separately per purpose: control-plane DB password,
   Forgejo authorization, webhook secret, credential-encryption key, model
   provider key, worker token and project bot key. Never commit them; keep
   environment files `0600`.

## Verification commands

```bash
nix flake check path:.                      # packages, NixOS modules, module checks
nix build path:#control-plane path:#agent-worker
task validate:fast                          # includes validate:packaging? run separately:
task validate:packaging                     # nix flake check
bash scripts/sbx-in-sbx-deployment.sh --check
```

Material limitations: `nix flake check path:.` evaluates packages and NixOS
module conditions; a real minimal host boot with systemd services, a signed-in
host `sbx` daemon and an external Forgejo/Actions runner is still required for
`07-dogfood-first-change` task 2.1/2.2 evidence.
