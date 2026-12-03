# Tasks

## 1. Application packages

- [ ] 1.1 Verify the locked Nix Go compiler supports `go.mod` 1.27.4; if needed, update the reviewed nixpkgs pin. Verify with `nix eval` and record the actual version in `changelog.md`.
- [ ] 1.2 Add `nix/packages/control-plane.nix` and `nix/packages/agent-worker.nix`, expose both and `packages.default` in `flake.nix`, and verify `nix build .#control-plane` and `nix build .#agent-worker` produce the expected executables. Record results in `changelog.md`.
- [ ] 1.3 Add package-build flake checks and a Taskfile packaging target; verify `nix flake check` and the target fail on a broken package fixture. Document build commands and limits beside the package work; update `changelog.md` with actual checks.

## 2. Reusable services

- [ ] 2.1 Add `nix/modules/control-plane.nix` with enable, package override, runtime settings and secret-file inputs; verify enabled and disabled NixOS evaluation and inspect generated unit for store-embedded secrets. Document required database setup and update `changelog.md`.
- [ ] 2.2 Add `nix/modules/agent-worker.nix` with the same service controls and dedicated identity; verify module evaluation, package override and that no database access is granted. Document worker isolation prerequisites and update `changelog.md`.
- [ ] 2.3 Export both modules through the flake, add their evaluation checks, and verify `nix flake check` and the Taskfile packaging target. Record checks and limitations in `changelog.md`.

## 3. Integration validation

- [ ] 3.1 Run `task validate:fast`, the packaging target, and `git diff --check`; report actual results, skipped checks and blockers in `changelog.md`. Verify the flake still exposes `devShells.default` and no `environment-worker` package is advertised.

## Workflow follow-up

- Obtain human Git review of the proposed sequencing and module trust boundary before implementation.
- After implementation, independent validation and human review, sync accepted behavior and archive this change with its changelog.
