# Design

## Context

The worker already creates a disposable workspace, a separate `HOME` and `XDG_*` directories, and launches OpenCode through `nix develop path:<workspace>`. It also starts the process in a new process group and terminates that group on cancellation. Those measures separate files by convention and path construction, not by an enforced kernel boundary. The agent still has the worker user's filesystem and network access.

## Trust boundary

The agent and the project commands are untrusted. The worker is trusted but must not become a privilege bridge. The control plane is trusted and holds long-lived credentials. The confinement boundary must protect:

- the operator's home and control-plane state;
- runtime secret files and the control-plane database;
- other attempts and their Git/inference grants;
- the pinned Nix store and project flake;
- arbitrary network egress, including host-local services.

The agent still needs its workspace, a private home, a private temp directory, read-only Nix and system runtime paths, the loopback control-plane endpoints and approved provider endpoints.

## Backend choice

The implementation should evaluate two native options before committing:

1. **bubblewrap** with explicit binds: workspace writable, agent home writable, temp writable, `/nix/store` read-only, minimal `/proc`, `/dev` and `/etc` read-only, `--unshare-net` plus a controlled network path or proxy.
2. **systemd-run** with a transient scope: `ProtectSystem=strict`, `ProtectHome=read-only` or `tmpfs`, `ReadWritePaths` for the allowlist, `PrivateTmp`, `NoNewPrivileges`, `RestrictAddressFamilies`, `IPAddressDeny`/`IPAddressAllow`, and `KillMode=control-group`.

Selection depends on verified behavior inside the project devShell: `nix develop` may need the Nix daemon socket or store access, and OpenCode may need loopback networking. The profile must be proven with the pinned OpenCode version rather than assumed. A bubblewrap profile is the likely first implementation because its bind mounts map directly to the allowlist; systemd remains the deployment integration.

The worker exposes an isolation profile capability. The first dogfooding profile may be `native-confined`; `disposable-fixture` remains explicitly unconfined and must not be presented as safe for untrusted projects.

## Data and policy ownership

- The control plane owns the approved isolation profile and policy revision.
- The worker owns enforcement and reports observed checks; it cannot relax the policy.
- Attempt results record the profile, backend version and checks. They do not record secret paths or values.
- If the control plane requests an unknown or unavailable profile, the worker fails closed.

## Recovery

- On worker restart, no attempt-owned process should survive; the worker reconciles and removes stale workspaces.
- On cancellation or timeout, termination covers the whole process group or systemd unit.
- Cleanup failures are reported as attempt failures, not silently ignored.
- A confinement verification failure prevents agent startup and leaves the workspace removable by the worker.

## Open research

- Verify bubblewrap availability and namespace permissions under the pinned Nix shell and the target systemd service.
- Verify whether `nix develop` can run with a read-only store and no daemon socket, or whether it needs a narrowly scoped daemon path.
- Verify OpenCode's actual network destinations for the compatible-provider path; the inference proxy should be the only provider-facing endpoint.
- Record the selected backend and policy in an ADR with negative-test evidence before enabling a non-fixture worker.

## Alternatives considered

- Separate Unix user only: useful defense in depth but insufficient without filesystem and network policy.
- Container per attempt: stronger isolation but adds a runtime dependency and image lifecycle; keep as a later profile.
- `chroot` only: rejected because it does not constrain network or process escape as directly as the candidates above.
