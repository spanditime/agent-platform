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
writable bind mounts, and pinned runtime roots (for example `/nix/store`) are
mounted with `:ro`. The `sbx` CLI is invoked with `--template <image>`,
`--cpus` and `--memory`; per-attempt egress destinations are added as
sandbox-scoped `sbx policy allow network --sandbox <name> <host[:port]>` rules
and the host-wide `default-deny-all` fallback remains required. Unapproved
egress is denied by default, and the sandbox-scoped allowlist is recorded in
attempt evidence.

Lifecycle: `sbx stop` is bounded by a grace interval, then `sbx rm --force`
escalates and removes the whole sandbox on cancellation, timeout or completion.
Leftover sandboxes are reconciled by worker-scoped `ap-<worker-prefix>-` names
before a new attempt launches, so a restarted worker does not leave or adopt
another worker's microVM. Preflight probes attempt a write outside the
allowlist, a read of an unmounted host path and a write into the read-only
runtime before the agent starts; failure refuses the attempt.

## Host daemon forwarding for in-sandbox testing

Docker Sandboxes do not nest. The worker supports forwarding through the
`SBX_DAEMON` environment variable (verified against the sbx v0.54.0 CLI) so
in-sandbox `sbx` invocations reach the host `sandboxd` daemon and create
sibling microVMs. On the host:

1. Run `sbx daemon status` and confirm the host daemon is running at its
   default socket (`~/.local/state/sandboxes/sandboxes/sandboxd/sandboxd.sock`).
2. Expose the daemon to the dev sandbox at `host.docker.internal:2375` (a host
   Unix-socket-to-TCP bridge bound to the host bridge address, or an equivalent
   operator-approved socket proxy). The `opencode-deepseek` mixin already
   allows egress to `host.docker.internal:2375`; the host daemon policy must
   keep that egress allowed.
3. Inside the dev sandbox set `SBX_DAEMON=tcp://host.docker.internal:2375` and
   verify with `sbx daemon status` and
   `bash tests/fixtures/isolation/sbx-interface.sh`.

The NixOS worker module sets `SBX_DAEMON` from `sandboxDaemon` and places
`sbx` on the service PATH through `sandboxPackage`. A missing CLI, stopped
daemon or unavailable image refuses the attempt; there is no unconfined
fallback. The minimal NixOS deployment steps are in
[docs/architecture/deployment-packaging.md](../architecture/deployment-packaging.md).

## Open research (still unverified)

- The exact sandbox image format and how the project flake's pinned agent
  executable is made available read-only inside the image.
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
