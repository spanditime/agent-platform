# Manual side-by-side sbx deployment evidence

Status: implemented and verified in iteration `06d-side-by-side-sbx-deployment-test`, 2026-12-18. Evidence is from the host Docker Sandboxes daemon and a disposable local deployment; no tokens, keys or authorization headers are included.

## Verified environment

- `sbx version v0.54.0 4bec4a5ce093466e54b034146965b143d065dc09`
- Host daemon: `sbx daemon status` reported `running` at `~/.local/state/sandboxes/sandboxes/sandboxd/sandboxd.sock`.
- `sbx policy ls` reported `default-deny-all` as the fallback (`network: deny when no rule decides`) and `sbx policy ls --json` included `host.docker.internal` from the host-daemon egress policy.
- `bash tests/fixtures/isolation/sbx-interface.sh` passed: default-deny present, host-daemon egress enabled, bounded create/remove cycle, no leftover shell sandbox.
- Go test/PG toolchain used from the repository devShell (`nix develop path:.`), Node 24, PostgreSQL 17, Go 1.27.4.

## Manual helper lifecycle

`sbx/setup-sbx.sh` keeps the existing interactive OpenCode launch path and adds explicit side-by-side lifecycle actions:

```bash
./sbx/setup-sbx.sh create --name <name> --workspace "$PWD" --image <available-template>
./sbx/setup-sbx.sh inspect --name <name> --json
./sbx/setup-sbx.sh exec --name <name> -- sh -c 'pwd'
./sbx/setup-sbx.sh stop --name <name>
./sbx/setup-sbx.sh remove --name <name>
./sbx/setup-sbx.sh deployment-test --name <name> --image <available-template>
```

The create path reads `execution.sandbox` from `project.yaml` when `yq` is available, creates a side-by-side sandbox through `sbx`/`sandboxd` with the profile image/template, CPU/memory limits, writable workspace/agent-home/tmp mounts and read-only `/nix/store` runtime mount (or `AP_SANDBOX_READONLY`), applies sandbox-scoped egress rules passed with `--egress`, and runs preflight checks before returning:

- default-deny policy is present;
- a write outside the writable allowlist (`/etc`) is denied;
- a read of a host path outside the mounted workspace is denied;
- the read-only runtime root cannot be written.

Verified with `--image sandbox-kit-assembled:c48da32efa7ef8dd`: inspect showed `cpus=2`, `memory=4g`, workspace rw, agent-home/tmp rw and `/nix/store:ro`; `exec` returned the workspace working directory; `stop` reached `stopped` (about 7 seconds, so the default bounded stop grace is 30s and forced cleanup uses a separate 5s grace); `remove` deleted the sandbox and private state directory. No sandbox name remained in `sbx ls -q`.

## Test deployment

`./sbx/setup-sbx.sh deployment-test` (run inside `nix develop path:.` because the host Go build needs the C toolchain in this environment) verified:

1. `sbx` daemon running, `default-deny-all` present, host-daemon egress enabled.
2. Side-by-side sandbox creation and preflight, workspace write visible on the host, and runtime/tool access (`/usr/local/bin/opencode`, `opencode v2.6.4` in the local template).
3. Disposable PostgreSQL 17 with all migrations applied.
4. Control plane `/healthz` (`alive`) and `/readyz` (`ready`).
5. Worker creation through the admin API, pending worker registration (`capabilities->>'runtime' = opencode`), pending wait behavior and token redaction from logs.
6. Sandbox stop/removal cleanup and private state removal.

Run command used:

```bash
nix develop path:. --command ./sbx/setup-sbx.sh deployment-test \
  --name ap-sbx-deploy-test --image sandbox-kit-assembled:c48da32efa7ef8dd
```

## Blockers and follow-up findings

- **Resolved 2026-12-19 — project profile is kits, not an image:** `project.yaml` previously named an unavailable image `docker.io/matthisk/opencode-agent:latest`. It now declares `execution.sandbox.kit: docker.io/sbx/opencode@sha256:3352ff...` and `execution.sandbox.kits: [docker.io/matthisk/nix-direnv-kit@sha256:c5865d...]`. The helper and worker launch with the base kit positional reference and `--kit` mixins; the kit supplies its own isolated Nix store and the host `/nix/store` is no longer mounted by default. `deployment-test` passes with the default project profile and in-sandbox runtime `opencode v2.6.4` plus `nix (Nix) 2.34.9`; OpenCode version mismatch with the project-flake 2.4.1 is treated as non-blocking for now.
- **Resolved 2026-12-19 — control plane rejects `docker-sandbox` capability profile:** the control plane now accepts both `disposable-fixture` and `docker-sandbox` worker capability profiles; `deployment-test` verifies a pending worker registering with `AP_EXECUTION_PROFILE=docker-sandbox`.
- **Resolved 2026-12-19 — `sbx` available inside the development sandbox:** `sbx/setup-sbx.sh` mounts the host `sbx` binary, `sandboxd` socket state and Docker Sandboxes auth/config paths into the dev sandbox; the `opencode-deepseek` mixin installs a `/usr/local/bin/sbx` wrapper using passwordless `sudo` and root symlinks. Verified in a disposable sandbox: `sbx version`, `sbx ls -q`, and `sbx create`/`sbx rm` of a sibling shell sandbox all worked from inside the sandbox as the agent user. Existing pre-change sandboxes must be recreated once to receive the mounts and updated mixin. **Security follow-up:** this host-daemon exposure is a temporary workaround and a security risk; as soon as Docker Sandboxes supports VM-in-VM/nested sandboxing, migrate to it and remove the host `sbx` CLI/socket/auth mounts and wrapper.
- **Full stack not exercised here:** Forgejo, Actions runner, live model inference and a real worker attempt are deferred to `06e-sbx-in-sbx-test-deployment` and `07-dogfood-first-change`.
- **Host build prerequisite:** outside `nix develop`, `go build` failed with `cgo: C compiler "gcc" not found`; run the deployment smoke inside the repository devShell or on a host with a C toolchain. This is an operator environment prerequisite, not a change to the sandbox contract.
