# Local Docker Sandboxes (sbx) setup

Local development helper only. It is not part of the worker execution path or a platform feature.

## DeepSeek OpenCode sandbox

The `opencode-deepseek/` declaration-only mixin extends Docker's `opencode` v3 workload:

- allows egress to `api.deepseek.com:443` and the host Nix cache at `localhost:8080`;
- runs an install-phase setup script when the sandbox is created to write `~/.config/opencode/deepseek.json` and set `OPENCODE_CONFIG` in `/etc/sandbox-persistent.sh`;
- configures OpenCode's `openai-compatible` provider with `baseURL: https://api.deepseek.com`, model limits (1M context / 384K output), and `DEEPSEEK_API_KEY`.

The setup script also adds the pinned published [`nix-direnv-kit`](https://github.com/matthisk/nix-direnv-kit) mixin (`docker.io/matthisk/nix-direnv-kit:0.2.0`), which provides single-user Nix with flakes, direnv and nix-direnv. The repo's `.envrc` (`use flake`) is then loaded automatically in agent bash commands and interactive shells. The kit prewarms the flake in the background on sandbox start; on a cold Nix cache the first bash command (including OpenCode's bash tool) waits until the devShell is ready, so do not replace the kit's `env.sh` with a non-blocking variant that silently skips the devShell. Override the kit reference with `NIX_DIRENV_KIT_REF`.

The setup script passes the host pull-through Nix cache (configured in `~/.nixos/modules/services/nix-cache-proxy.nix` on `127.0.0.1:8080`) to the kit as `nix-direnv-kit.localCache=http://host.docker.internal:8080` when `http://127.0.0.1:8080/nix-cache-info` is reachable on the host. Override the sandbox address with `NIX_DIRENV_KIT_LOCAL_CACHE`; set it to an empty string to disable the local cache. A cache on another host or port also needs an sbx network allow rule.

The host keeps the real DeepSeek API key out of the sandbox via a custom sbx secret. Inside the sandbox `DEEPSEEK_API_KEY` contains only the sbx placeholder; the host proxy replaces the placeholder in outbound requests to `api.deepseek.com`.

## Usage

From the repository root:

```bash
export DEEPSEEK_API_KEY=...   # optional; sbx prompts if unset
./sbx/setup-sbx.sh
```

The script:

1. checks for an existing `DEEPSEEK_API_KEY` custom secret, otherwise stores one with `sbx secret set-custom --host api.deepseek.com --env DEEPSEEK_API_KEY`;
2. validates the local mixin with `sbx kit validate`;
3. runs `sbx run opencode --name agent-platform-deepseek --kit ./sbx/opencode-deepseek --kit docker.io/matthisk/nix-direnv-kit:0.2.0 --kit-arg deepseek_model=... .`.

To replace a regenerated key (prompts silently, or uses `DEEPSEEK_API_KEY` if set):

```bash
./sbx/setup-sbx.sh --update-key
```

The existing secret is updated in place with the same placeholder, so running sandboxes keep working.

Override defaults with environment variables:

- `SBX_NAME` (default `agent-platform-deepseek`)
- `DEEPSEEK_MODEL` (default `deepseek-flash`)
- `NIX_DIRENV_KIT_REF` (default `docker.io/matthisk/nix-direnv-kit:0.2.0`)
- `NIX_DIRENV_KIT_LOCAL_CACHE` (default `http://host.docker.internal:8080` when the host cache is reachable; empty disables it)

An existing sandbox keeps its original kit configuration. To add nix-direnv to an existing sandbox (recreates its container, preserving the workspace and kit volumes):

```bash
sbx kit add agent-platform-deepseek docker.io/matthisk/nix-direnv-kit:0.2.0
```

Or remove it with `sbx rm agent-platform-deepseek -f` before relaunching after editing the kit, or pass a different `SBX_NAME`.

## Syncing the repository

The setup script bind-mounts the repository read-write into the sandbox, so edits made on the host or inside the sandbox are visible from the other side immediately.

```bash
./sbx/sync-sbx.sh          # reports the live bind mount
./sbx/sync-sbx.sh push     # local -> sandbox workspace for non-mounted workspaces
./sbx/sync-sbx.sh pull     # sandbox workspace -> local for non-mounted workspaces
```

`SBX_NAME` selects the sandbox (default `agent-platform-deepseek`).

## Side-by-side sandbox lifecycle helper

`sbx/setup-sbx.sh` keeps the interactive OpenCode setup as its default mode and adds explicit worker-shaped side-by-side lifecycle actions:

```bash
./sbx/setup-sbx.sh create --name <name> [--workspace PATH] [--kit KIT] [--mixin KIT]... \
  [--cpus N] [--memory SIZE] [--egress HOST[:PORT]]... [--read-only PATH]...
./sbx/setup-sbx.sh inspect --name <name> --json
./sbx/setup-sbx.sh exec --name <name> [--workdir PATH] -- COMMAND...
./sbx/setup-sbx.sh stop --name <name>
./sbx/setup-sbx.sh remove --name <name>
./sbx/setup-sbx.sh deployment-test --name <name> [--kit KIT] [--mixin KIT]...
```

Create resolves the project sandbox profile from `project.yaml` when `yq` is available: the base agent `kit` (for example `docker.io/sbx/opencode@sha256:...`), optional `kits` mixins (for example the `nix-direnv-kit` that supplies Nix), CPU/memory limits and writable `workspace`/`agent-home`/`tmp` mounts. `--kit` overrides the base kit and `--mixin` appends mixins. It applies only sandbox-scoped egress allow rules given with `--egress`, runs preflight checks for default-deny and outside write/read denial (plus read-only-root checks when `--read-only` or `AP_SANDBOX_READONLY` is set), and cleans up the sandbox and private state on preflight or teardown failure. The kit's own isolated Nix store is used; host `/nix/store` is not mounted by default because it would shadow the kit store. A missing `sbx`, stopped/unreachable daemon or unavailable kit fails clearly; there is no unconfined fallback.

`deployment-test` creates a side-by-side sandbox, verifies confinement, workspace visibility, in-sandbox `opencode` and `nix`, runs a disposable PostgreSQL/control-plane/pending-worker smoke with the `docker-sandbox` profile and removes everything on exit. Run it inside `nix develop path:.` (the host Go build needs the devShell C toolchain). See [docs/knowledge/sbx-side-by-side-deployment.md](../docs/knowledge/sbx-side-by-side-deployment.md) for verified commands, limitations and follow-up evidence.

When running inside a development sandbox with host-daemon forwarding, agent-home/tmp state must be visible to the host daemon; `/tmp` inside the sandbox is not. Use a workspace path for the local state and its host-visible path for mounts:

```bash
SBX_STATE_DIR="$PWD/.ap-sbx-state" ./sbx/setup-sbx.sh deployment-test --name ap-deploy-test
# Or, if the sandbox path differs from the host path:
# SBX_STATE_DIR=<sandbox-path> SBX_STATE_HOST_DIR=<host-path> ./sbx/setup-sbx.sh create ...
```

## Using `sbx` inside the development sandbox

`./sbx/setup-sbx.sh` mounts the host `sbx` CLI binary at `/usr/local/libexec/sbx`, the host `sandboxd` state socket directory at `/home/agent/.local/state/sandboxes/sandboxes`, and the host Docker Sandboxes auth/config paths into the development sandbox. The `opencode-deepseek` mixin installs a small `/usr/local/bin/sbx` wrapper that reuses those mounts and invokes the CLI as root (the socket peer identity exposed through the sandbox mount is UID 0; passwordless `sudo` is available to the sandbox agent user). This makes `sbx exec -it <dev-sandbox> sbx ...` work and lets the in-sandbox CLI create sibling microVMs instead of attempting nested sandboxes. Recreate an existing pre-change sandbox once (`sbx rm <name> -f && ./sbx/setup-sbx.sh`) so the mounts and updated kit are present.

**Security follow-up:** giving a sandbox access to the host `sbx` binary/socket and Docker Sandboxes auth/config is a temporary development workaround and is a security risk because the sandbox can control the host daemon. As soon as Docker Sandboxes supports running a VM inside a sandbox (`sbx` nested virtualization/VM-in-VM), migrate to that mechanism instead of exposing the host `sbx` CLI/socket to sandboxes, and remove these mounts and wrapper.

## Launching sibling microVMs (host daemon forwarding)

Docker Sandboxes do not nest, so a worker running inside this dev sandbox cannot
launch a nested `sbx` microVM. Instead, `./sbx/setup-sbx.sh` shares the host
`sandboxd` socket state and config with the dev sandbox and exposes the host
`sbx` CLI, so in-sandbox `sbx` invocations create **sibling** microVMs at the
host level. When the host daemon is unreachable, the CLI/worker fails closed
rather than degrading to an unconfined launch.

The host-daemon egress policy (`host.docker.internal:2375`) remains checked by
the isolation fixture, although the verified v0.54.0 in-sandbox CLI path uses
the mounted socket rather than a TCP bridge; `SBX_DAEMON` did not redirect the
CLI in this environment. The isolation fixture
(`tests/fixtures/isolation/sbx-interface.sh`) still verifies default-deny and
host-daemon policy prerequisites.

```bash
# From inside the dev sandbox, launch a sibling microVM on the host:
sbx run opencode --name agent-platform-sibling \
  --kit docker.io/matthisk/nix-direnv-kit:0.2.0 .
```

The worker's `sandboxDaemon` module setting still exports `SBX_DAEMON` for
service environments; in-sandbox manual/worker CLI use relies on the mounted
socket and `/usr/local/bin/sbx` wrapper. See `docs/knowledge/sbx-interface.md`
and `docs/architecture/deployment-packaging.md` for verified evidence and steps.

## Manual equivalent

```bash
printf '%s' "$DEEPSEEK_API_KEY" | sbx secret set-custom \
  --host api.deepseek.com --env DEEPSEEK_API_KEY --value-stdin

sbx run opencode --name agent-platform-deepseek \
  --kit ./sbx/opencode-deepseek \
  --kit-arg deepseek_model=deepseek-flash \
  --kit docker.io/matthisk/nix-direnv-kit:0.2.0 \
  --kit-arg nix-direnv-kit.localCache=http://host.docker.internal:8080 \
  .
```
