# Docker Sandboxes (`sbx`) interface evidence

Dated evidence for the Docker Sandboxes runtime interface, recorded against the
host `sbx` daemon before implementation relies on it. This is the verification
surface for the `execution-isolation` capability (iteration `11-docker-sandbox-execution`).

- **Recorded**: 2026-12-18
- **Version**: `sbx version v0.54.0` (commit `4bec4a5ce093466e54b034146965b143d065dc09`)
- **Host daemon**: `sandboxd`, status `running`, socket `~/.local/state/sandboxes/sandboxes/sandboxd/sandboxd.sock`

## Interface facts (verified)

- **Default-deny egress** is the actual sandbox behavior: the `default-deny-all`
  policy reports `network: deny when no rule decides`. Unlisted destinations are
  denied unless an allow rule matches.
- **Filesystem allowlist** is enforced by policy: `local-policy` carries
  `filesystem read: 1 allow; filesystem write: 1 allow` rules, so the agent is
  confined to explicitly allowed read/write roots rather than the whole host.
- **Read-only mounting**: `sbx run` accepts workspace arguments of the form
  `PATH[:TARGET][:ro]`. Appending `:ro` mounts a workspace (or a single file)
  read-only — the mechanism for exposing the pinned runtime, toolchain and Nix
  store inputs without letting the agent modify them.
- **Resource limits**: `sbx create`/`sbx run` accept `--cpus` and `--memory`
  (cloud shapes default to 2 CPUs / 4 GiB).
- **Cleanup**: `sbx rm SANDBOX --force` stops and removes the container, deletes
  sandbox state and sandbox-scoped secrets (idempotent, host-mount directories
  kept); `sbx prune` removes stopped sandboxes; `sbx stop` stops without removing.
- **Network rule matching**: rules match the hostname a connection names (TLS SNI
  or HTTP Host). Host-address-level matching has documented edge cases (see
  `sbx policy --help`), which is why the profile treats egress as a strict,
  hostname-scoped allowlist.

## Worker launch path and lifecycle

The worker resolves `execution.sandbox` from `project.yaml` at the exact attempt
revision and maps the writable allowlist labels to concrete mounts:
`workspace` is the primary workspace, `agent-home` and `tmp` are additional
writable bind mounts. The profile names a base agent `kit` and optional `kits`
mixins (for example `docker.io/sbx/opencode@sha256:...` plus
`docker.io/matthisk/nix-direnv-kit@sha256:...`). The `sbx` CLI is invoked with
the base kit as the positional agent/kit reference, each mixin via `--kit`,
and `--cpus`/`--memory`; optional read-only host roots (for example
`AP_SANDBOX_READONLY`) are mounted with `:ro`. The kit supplies its own isolated
Nix store; host `/nix/store` is not mounted by default because it shadows the
kit store. Per-attempt egress destinations are added as sandbox-scoped
`sbx policy allow network --sandbox <name> <host[:port]>` rules and the
host-wide `default-deny-all` fallback remains required. Unapproved egress is
denied by default, and the sandbox-scoped allowlist is recorded in attempt
evidence.

Lifecycle: `sbx stop` is bounded by a grace interval, then `sbx rm --force`
escalates and removes the whole sandbox on cancellation, timeout or completion.
Leftover sandboxes are reconciled by worker-scoped `ap-<worker-prefix>-` names
before a new attempt launches, so a restarted worker does not leave or adopt
another worker's microVM. Preflight probes attempt a write outside the
allowlist, a read of an unmounted host path and a write into the read-only
runtime before the agent starts; failure refuses the attempt.

## Host daemon forwarding for in-sandbox testing

Docker Sandboxes do not nest. The verified v0.54.0 mechanism for
`sbx exec -it <dev-sandbox> sbx` is to expose the static host `sbx` CLI and the
host `sandboxd` socket/config state into the dev sandbox:

1. `./sbx/setup-sbx.sh` mounts the host `sbx` binary at
   `/usr/local/libexec/sbx`, host
   `~/.local/state/sandboxes/sandboxes` at
   `/home/agent/.local/state/sandboxes/sandboxes`, and host Docker Sandboxes
   auth/config paths under `/home/agent/`.
2. The `opencode-deepseek` mixin installs a `/usr/local/bin/sbx` wrapper that
   links root's state/config paths to the mounted agent paths and invokes the
   binary via passwordless `sudo` (the mounted socket peer reports UID 0).
3. Inside the dev sandbox, `sbx version`, `sbx ls` and
   `sbx create --name ... shell` create sibling microVMs through the host
   daemon. Existing pre-change sandboxes must be recreated once to pick up the
   mounts and updated mixin.

The `SBX_DAEMON` environment variable did not redirect the v0.54.0 CLI in this
environment; the documented socket/config mounts above are the verified path.
The NixOS worker module still passes `sandboxDaemon` as `SBX_DAEMON` for worker
service environments, but in-sandbox manual/worker CLI use relies on the
mounted socket and wrapper.

**Security follow-up:** exposing the host `sbx` CLI, `sandboxd` socket/state and
Docker Sandboxes auth/config to a sandbox is a temporary development
workaround and is a security risk (the sandbox can drive the host daemon).
As soon as Docker Sandboxes supports nested VM-in-VM sandboxing, migrate to
that mechanism and remove the host `sbx` CLI/socket/config mounts and wrapper.

The NixOS worker module sets `SBX_DAEMON` from `sandboxDaemon` and places
`sbx` on the service PATH through `sandboxPackage`. A missing CLI, stopped
daemon or unavailable kit refuses the attempt; there is no unconfined
fallback. The minimal NixOS deployment steps are in
[docs/architecture/deployment-packaging.md](../architecture/deployment-packaging.md).

## Open research (still unverified)

- Keeping the project-flake-pinned OpenCode 2.4.1 version alongside the
  in-sandbox kit OpenCode 2.6.4; version mismatch is currently treated as
  non-blocking while the kit/CLI and sandbox deployment path are stabilized.
- **Migrate as soon as available:** replace host `sbx` CLI/socket/auth mounts
  with Docker Sandboxes VM-in-VM/nested virtualization support when sbx adds
  it; exposing the host daemon to a sandbox is only a temporary workaround and
  is a security issue.
- Whether egress allowlist entries can additionally be expressed as CIDR or
  labels beyond the hostname-scoped form verified here.
- Whether host-wide policy broadening can be fully narrowed per sandbox; the
  current implementation relies on the global `default-deny-all` fallback plus
  sandbox-scoped allow rules, and does not remove pre-existing global allows.
- Whether `execution.sandbox` resource limits need per-workload overrides
  (deferred to M3 per-role model routing).

The real-backend fixture (`tests/fixtures/isolation/sbx-interface.sh`) is gated
behind a host-daemon reachability check and reports a skipped prerequisite when
the daemon is unreachable; it never reports passing without running.
