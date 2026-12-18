# Changelog — 06g-project-sandbox-kit-profile

## Work completed

- Replaced `execution.sandbox.image` with required base `kit` and optional `kits` mixins in the project schema, `project.yaml`, managed-project template and project-contract docs. The repository now uses `docker.io/sbx/opencode@sha256:3352ff419c8c808cc8735b18eedf51daa107fb4f20821c3bc2e84106a26d942c` with `docker.io/matthisk/nix-direnv-kit@sha256:c5865d25e0d0f3ab949b15da8eb7d81a2ddc7852beed3dff8212ce94e795491e`.
- Updated `internal/worker/isolation` and `cmd/agent-worker` to validate kit references, launch `sbx create` with the base kit positional and mixins via `--kit`, record kit evidence, and stop mounting host `/nix/store` implicitly (kit Nix store isolation).
- Updated the control plane to accept `disposable-fixture` and `docker-sandbox` worker capability profiles; added `cmd/control-plane/worker_identity_test.go`.
- Updated `sbx/setup-sbx.sh`, `sbx/deployment-test.sh` and the `opencode-deepseek` mixin: side-by-side create uses kit/mixin options; dev sandboxes mount the host `sbx` binary, sandboxd state/socket directory and Docker Sandboxes auth/config, with a `/usr/local/bin/sbx` wrapper so `sbx exec -it <dev-sandbox> sbx ...` works.
- Updated `scripts/validate-project.mjs` so active delta specs may reference existing accepted requirement IDs when modifying/removing behavior while still rejecting duplicate new IDs.
- Updated `sbx/README.md`, `docs/architecture/api.md`, `docs/architecture/deployment-packaging.md`, `docs/knowledge/sbx-interface.md`, `docs/knowledge/sbx-side-by-side-deployment.md` and `docs/product/project-contract.md`.

## Validation actually run

- `nix develop path:. --command bash -lc 'openspec validate --changes --strict'` — passed (9 changes).
- `nix develop path:. --command bash -lc 'go test ./...'` — passed.
- `nix develop path:. --command ./sbx/setup-sbx.sh deployment-test --name ap-sbx-deploy-kit-test` — passed with the default project kit profile: create/preflight, workspace write/host visibility, in-sandbox `opencode v2.6.4` and `nix (Nix) 2.34.9`, PostgreSQL migrations, control plane `/healthz`/`/readyz`, pending worker registration with `AP_EXECUTION_PROFILE=docker-sandbox`, cleanup.
- Disposable dev-sandbox check with the updated `opencode-deepseek` mixin and host mounts — passed: as agent user, `sbx version`, `sbx ls -q`, and `sbx create --name ap-sibling-from-dev --no-progress shell` / `sbx rm --force` worked from inside the sandbox.
- `bash -n sbx/setup-sbx.sh sbx/deployment-test.sh` and `sbx kit validate sbx/opencode-deepseek` — passed.
- `task validate:fast` — passed after changelog and validator fix (OpenSpec, project contract, contracts, protected-path hook, Go tests, unit coverage gate, `go vet`, architecture checks).
- `openspec archive 06g-project-sandbox-kit-profile --yes` — synced the updated `execution-isolation` requirement into main specs.
- `git diff --check` — passed.

## Material limitations

- Existing `agent-platform-deepseek` sandboxes created before this change must be recreated once (`sbx rm agent-platform-deepseek -f && ./sbx/setup-sbx.sh`) to receive the sbx CLI/daemon mounts and updated mixin.
- The kit supplies OpenCode 2.6.4 while the managed-project flake resolves 2.4.1; version parity is treated as non-blocking for now while focusing on the kit/CLI/deployment path.
- Full Forgejo/Actions/live-agent/real worker attempt deployment remains for `06e`/`07`.
