# Design

## Context

Docker Sandboxes v0.54.0 distributes built-in agents as kits (`sbx kit inspect docker.io/sbx/opencode` resolves to `docker.io/sbx/opencode@sha256:3352ff...`). Kit inspection also showed the mixin `docker.io/matthisk/nix-direnv-kit` supplies an isolated Nix store, `direnv` and Nix in the sandbox. The previous `execution.sandbox.image: docker.io/matthisk/opencode-agent:latest` was not available, and mounting host `/nix/store:ro` over the kit store broke the in-sandbox Nix profile.

## Profile model

`execution.sandbox` now declares:

```yaml
sandbox:
  backend: docker-sandboxes
  kit: docker.io/sbx/opencode@sha256:...
  kits:
    - docker.io/matthisk/nix-direnv-kit@sha256:...
  writableAllowlist: [workspace, agent-home, tmp]
  egressAllowlist: [control-plane-inference, git-broker, approved-providers]
  resourceLimits: {cpu: "2", memory: 4Gi, timeout: 30m}
```

`kit` is the positional base agent/kit reference passed to `sbx create`; each `kits` entry is passed as `--kit <mixin>`. Validation rejects missing base kits, whitespace/malformed references, duplicate references and a base kit repeated as a mixin. The profile remains the single authority resolved per attempt revision.

## Sandbox backend

`internal/worker/isolation` parses and validates kits, passes the base kit positionally and mixins via `--kit`, and keeps the existing writable mounts, CPU/memory limits, sandbox-scoped egress, probe checks, lifecycle and fail-closed error handling. The implicit host `/nix/store` read-only mount is removed for kit profiles because it shadows the kit's isolated store and breaks `nix`; read-only host roots remain opt-in via `AP_SANDBOX_READONLY` (worker) or `--read-only` (operator helper). Evidence records the kit and mixins instead of an image.

## Capability registration

The control plane accepts the `docker-sandbox` worker profile in addition to `disposable-fixture`, rejecting any other profile as `unsupported_capabilities`. Registration remains pending/wait-for-activation behavior; no policy state is broadened.

## In-sandbox sbx CLI

The manual dev sandbox created by `sbx/setup-sbx.sh` mounts the host `sbx` static CLI binary at `/usr/local/libexec/sbx`, the host `sandboxd` state directory at `/home/agent/.local/state/sandboxes/sandboxes`, and host Docker Sandboxes auth/config paths. The `opencode-deepseek` mixin installs `/usr/local/bin/sbx` which creates root symlinks to the mounted state/config paths and invokes the binary with passwordless `sudo` (the socket peer identity via the sandbox mount is UID 0). This lets `sbx exec -it <dev-sandbox> sbx ...` create sibling microVMs through the host daemon. Existing sandboxes require one recreation.

## OpenCode version

The kit supplies OpenCode 2.6.4 while the managed-project flake supplies 2.4.1. The worker still resolves the project-flake executable inside the sandbox via `nix develop`; the version difference is treated as non-blocking while focusing on the kit/CLI/deployment path. Full pinned-version parity remains follow-up work for `06e`.
