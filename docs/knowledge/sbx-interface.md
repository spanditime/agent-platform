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

## Open research (still unverified)

- The exact sandbox image format and how the project flake's pinned agent
  executable is made available read-only inside the image.
- Whether egress allowlist entries can be expressed as CIDR or labels (currently
  hostname-scoped), and how they are validated.
- The precise host-daemon socket forwarding mechanism into the dev sandbox
  (socket mount vs CLI endpoint configuration) so in-sandbox `sbx` calls create
  sibling microVMs; the `opencode-deepseek` mixin currently allows
  `host.docker.internal:2375` as a placeholder.
- Whether `execution.sandbox` resource limits need per-workload overrides
  (deferred to M3 per-role model routing).

The real-backend fixture (`tests/fixtures/isolation/sbx-interface.sh`) is gated
behind a host-daemon reachability check and reports a skipped prerequisite when
the daemon is unreachable; it never reports passing without running.
