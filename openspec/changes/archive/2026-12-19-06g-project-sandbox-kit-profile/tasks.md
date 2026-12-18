# Tasks

## 1. Kit profile contract

- [x] 1.1 Replace `execution.sandbox.image` with required `kit` and optional `kits` in `contracts/project/schema.json`, `project.yaml`, `templates/managed-project/project.yaml` and `docs/product/project-contract.md`; pin this repository to the `docker.io/sbx/opencode` kit and `docker.io/matthisk/nix-direnv-kit` mixin.
- [x] 1.2 Update `internal/worker/isolation` and `cmd/agent-worker` to parse/validate kits, launch with positional base kit and `--kit` mixins, record kit evidence, and remove the implicit host `/nix/store` mount that shadows the kit Nix store.

## 2. Capability profile and tests

- [x] 2.1 Accept both `disposable-fixture` and `docker-sandbox` worker capability profiles in the control plane and reject unknown profiles.
- [x] 2.2 Update isolation/worker/control-plane tests for kits and profile acceptance; verify `go test ./...` passes.

## 3. Manual sbx setup and in-sandbox CLI

- [x] 3.1 Update `sbx/setup-sbx.sh`, `sbx/deployment-test.sh` and `sbx/opencode-deepseek/opencode-deepseek.yaml` for kit/mixin profiles and mount the host sbx CLI, daemon socket state and auth/config into the dev sandbox with a `/usr/local/bin/sbx` wrapper.
- [x] 3.2 Verify inside a disposable dev sandbox that `sbx version`, `sbx ls -q`, and sibling `sbx create`/`sbx rm` work as the agent user; verify `sbx/setup-sbx.sh deployment-test` passes with the default project kit profile and a `docker-sandbox` pending worker.

## 4. Evidence and handoff

- [x] 4.1 Update `sbx/README.md`, `docs/architecture/deployment-packaging.md`, `docs/architecture/api.md`, `docs/knowledge/sbx-interface.md` and `docs/knowledge/sbx-side-by-side-deployment.md` with verified kit/CLI evidence and the recreate note for existing dev sandboxes.
- [x] 4.2 Run `task validate:fast`, `git diff --check` and record actual results/limitations in `changelog.md`; submit for human Git review.

## Workflow follow-up

- Existing `agent-platform-deepseek` sandboxes must be recreated once to receive the sbx CLI/daemon mounts and updated mixin.
- Archive after validation and human Git review.
