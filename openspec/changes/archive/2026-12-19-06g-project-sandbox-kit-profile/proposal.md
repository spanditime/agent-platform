# Proposal

## Why

Docker Sandboxes distributes OpenCode as a kit (`docker.io/sbx/opencode`), not a standalone container image. The project profile's `execution.sandbox.image` pointed at an unavailable image, the control plane rejected the real `docker-sandbox` worker capability profile, and the manual development sandbox lacked the `sbx` CLI needed to create sibling microVMs. These blockers prevent a verified operator/worker sandbox deployment.

## What Changes

- Replace the sandbox profile's container `image` field with a base `kit` reference and optional `kits` mixin list; kernel sandbox profile validation rejects missing/duplicate or malformed kit references.
- Update the Docker Sandboxes backend to launch the base kit positionally and pass mixin kits with `--kit`, while keeping CPU/memory limits, writable mounts, egress rules, lifecycle and fail-closed checks. Remove the implicit host `/nix/store` read-only mount because kit-provided Nix stores must not be shadowed; host read-only roots remain opt-in.
- Update the repository, managed-project template, example manifests and project contract documentation to the kit profile (`docker.io/sbx/opencode` + `docker.io/matthisk/nix-direnv-kit`).
- Accept both `disposable-fixture` and `docker-sandbox` worker capability profiles in the control plane, rejecting unknown profiles.
- Update the manual sbx setup/helper to use kit/mixin options, run the deployment smoke against the default kit profile with a `docker-sandbox` pending worker, and make `sbx` available inside the development sandbox by mounting the host CLI/daemon socket/auth state and installing a wrapper in the project mixin.
- Record dated evidence and treat the OpenCode 2.6.4 kit version as non-blocking relative to the project-flake 2.4.1 for now.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `execution-isolation`: sandbox profiles declare a kit and optional mixins instead of an image; the sandbox uses the kit-supplied runtime/Nix store with host read-only roots opt-in.

## Impact

Affected areas are `contracts/project/schema.json`, `project.yaml`, managed-project templates/docs, `internal/worker/isolation`, `cmd/agent-worker`, `cmd/control-plane/worker_identity.go`, `sbx/` helpers and mixin, tests and knowledge docs. Human Git review is required for the project contract and isolation boundary change.
