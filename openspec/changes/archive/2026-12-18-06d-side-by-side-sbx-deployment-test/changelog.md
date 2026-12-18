# Changelog — 06d-side-by-side-sbx-deployment-test

## Work completed

- Extended `sbx/setup-sbx.sh` with explicit side-by-side lifecycle actions (`create`, `inspect`, `exec`, `stop`, `remove`/`rm`, `deployment-test`) while preserving the existing interactive OpenCode/DeepSeek launch path. The create path resolves `execution.sandbox` from `project.yaml` when `yq` is available, mounts writable workspace/agent-home/tmp and read-only runtime roots, applies CPU/memory limits and sandbox-scoped egress, runs default-deny/outside-write/outside-read/read-only preflight checks, and fails clearly on a missing `sbx`, daemon or image. Teardown removes the sandbox and private state directory.
- Added `sbx/deployment-test.sh`: creates the side-by-side sandbox, verifies workspace write/host visibility and runtime access, runs a disposable PostgreSQL 17 + migrations + control plane `/healthz`/`/readyz` + pending worker registration smoke, checks worker-token log redaction and cleans up.
- Updated `sbx/README.md`, `docs/architecture/deployment-packaging.md`, `README.md` and `docs/knowledge/README.md`, and recorded dated evidence and blockers in `docs/knowledge/sbx-side-by-side-deployment.md`.

## Validation actually run

- `bash tests/fixtures/isolation/sbx-interface.sh` — passed (`sbx v0.54.0`, default-deny present, host-daemon egress enabled, cleanup with no leftover sandbox).
- `nix develop path:. --command ./sbx/setup-sbx.sh deployment-test --name ap-sbx-deploy-test --image sandbox-kit-assembled:c48da32efa7ef8dd` — passed: side-by-side create/preflight, workspace write and host visibility, `opencode v2.6.4` available in the sandbox, PostgreSQL migrations, control-plane health/readiness, pending worker registration with token redaction, sandbox/state cleanup.
- Manual lifecycle check: `create`/`inspect --json`/`exec`/`stop`/`remove` — passed; inspect showed rw workspace, agent-home, tmp and `/nix/store:ro`; `stop` reached `stopped`; remove left no named sandbox or state directory.
- Default profile image check: `./sbx/setup-sbx.sh create --workspace "$PWD"` failed clearly with `403 Forbidden` for `docker.io/matthisk/opencode-agent:latest` and left no private state directory.
- `nix develop path:. --command task validate:fast` — passed (OpenSpec changes, project/contract schemas, protected-path hook, Go unit tests, unit coverage gate, `go vet`, architecture checks).
- `git diff --check` — passed.
- Cleanup check after runs: `sbx ls -q` contained only the pre-existing `agent-platform-deepseek`; no manual side-by-side state directories remained.

## Material limitations and blockers

- `project.yaml`'s declared sandbox image `docker.io/matthisk/opencode-agent:latest` is unavailable in this environment (Docker Hub access denied/403). The helper fails closed; the deployment smoke used the explicit local template `sandbox-kit-assembled:c48da32efa7ef8dd` (opencode v2.6.4, not the repository-pinned 2.4.1). A reviewed project change must select a verified available/pinned image before real worker attempts or `06e`.
- The control plane rejects a worker registering the `docker-sandbox` capability profile with `400 unsupported_capabilities` (`cmd/control-plane/worker_identity.go` accepts only `disposable-fixture`). The pending-worker smoke therefore used `AP_EXECUTION_PROFILE=disposable-fixture`; this is a blocker for `06e` and the first real worker deployment.
- The deployment smoke ran inside `nix develop path:.`; outside the devShell the host Go build failed because `gcc` was unavailable for cgo.
- Forgejo, Actions runner, live model inference, a real agent attempt and full sbx-in-sbx deployment were not exercised here; they belong to `06e-sbx-in-sbx-test-deployment` and `07-dogfood-first-change`.
- No skipping or weakening of isolation checks was applied; the image and capability-profile failures were reported as blockers in the evidence note. Human Git review and merge remain required.
