# Proposal

## Why

The platform flake currently supplies only a development shell, so the existing Go executables cannot be consumed as reproducible application packages or reusable NixOS services. A small packaging slice before broader M8 release work would make M1 deployment experiments repeatable.

## What Changes

- Add flake packages for the implemented control plane and agent worker, with the control plane as `packages.default`.
- Add reusable NixOS modules for those two services and flake checks for package builds.
- Keep `devShells.default` and its development-tool role.
- Reserve `packages.environment-worker` for the M5 implementation; do not advertise a deployable provisioning worker now.
- Add Taskfile validation for flake evaluation and builds, and document service configuration and deployment limits.

## Capabilities

### New Capabilities

- `application-packaging`: Reproducible packages and reusable service modules for implemented platform executables.

### Modified Capabilities

None.

## Impact

This is newly proposed deployment behavior based on the implemented Go command directories and the approved Nix direction in `docs/architecture/technology-stack.md` and `docs/architecture/repository-layout.md`. It advances a narrow part of M8 release packaging while M1 remains pending review; it does not mark M8 or environment provisioning delivered. Affected files are `flake.nix`, `nix/packages/`, `nix/modules/`, `Taskfile.yml`, and deployment documentation. No API, domain policy, managed-project runtime contract, or production system changes. The flake input update, module defaults, and milestone sequencing need human Git review before implementation and integration under GOV-001, GOV-003 and GOV-010.
