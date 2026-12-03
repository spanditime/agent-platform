# Design

## Context

See [proposal.md](proposal.md). The root flake currently exposes only development shells. `cmd/control-plane` and `cmd/agent-worker` are implemented Go commands; `cmd/environment-worker` is a placeholder for later provisioning work. `go.mod` requires Go 1.27.4. The worker currently expects runtime environment values such as `AP_WORKER_ID`, `AP_WORKER_TOKEN`, and `AP_WORKER_MODEL`.

## Goals / Non-Goals

**Goals:** Build both implemented binaries from the locked source and provide NixOS units whose runtime configuration remains an operator choice.

**Non-Goals:** A production deployment, database provisioning, credential generation, managed-project agent installation, or a runnable environment provisioning service.

## Decisions

1. Define one Nix package expression per implemented command under `nix/packages/`, and expose them through `flake.nix` for both existing Linux systems. `packages.default` aliases the control plane. Keep the existing dev shell output. This follows the requested reusable flake layout; a single monolithic package would make worker and control-plane upgrades inseparable. Pin Go dependencies with the Nix Go module hash and verify the locked toolchain supports the declared Go version before implementation. If it does not, update the flake input in the reviewed change rather than weaken `go.mod`.
2. Add independent modules under `nix/modules/`. Each module defaults to its matching flake package and exposes a package override, enable flag, and environment-file path plus nonsecret settings. Use systemd dynamic or dedicated identities with restricted writable paths. Keep tokens and database credentials in operator-provided files read at service start. This avoids embedding secrets in Nix derivations or generated unit text. The control-plane module may require an existing PostgreSQL connection but does not manage PostgreSQL.
3. Keep `environment-worker` absent from package and module outputs until its executable and service contract are implemented at M5. A stub package would imply a deployable provisioning capability that does not exist.
4. Put package-build and module-evaluation checks in `checks`, then expose a `Taskfile.yml` validation target. A disposable NixOS evaluation fixture should prove enable, disable, package override, and secret-file wiring. Package checks must build the actual commands.

These modules start processes only. The control plane retains all scheduling and approval authority; the worker receives no database access or integration authority. Runtime restart behavior is delegated to systemd while application recovery remains governed by the existing M1 contracts. The operator remains responsible for host isolation, service credentials, and project-runtime restrictions. This change requires a reviewed ADR if implementation reveals a material new trust boundary.

## Risks / Trade-offs

- [The locked nixpkgs Go compiler may lag `go.mod`] → Check the compiler version first and pin a compatible input through Git review.
- [Nix evaluation can accidentally materialize credentials] → Accept secret file paths only and inspect generated units for secret values.
- [A buildable worker can still lack safe host isolation] → Document its deployment prerequisites and do not claim production readiness from a successful package build.
- [Module options can drift from runtime variables] → Keep the module surface minimal and validate it against the current command configuration.

## Migration Plan

Existing `nix develop` users continue with the same shell. Operators can import and enable either module independently after supplying runtime configuration. Rollback is disabling the new service or selecting the previous flake revision; no persisted data migration is introduced.
