# Design

## Context

The host runs Docker Sandboxes (`sbx` v0.54.0, `sandboxd` through `~/.local/state/sandboxes/sandboxes/sandboxd/sandboxd.sock`), and the repository already records verified interface facts in `docs/knowledge/sbx-interface.md`. `sbx/setup-sbx.sh` currently stores the DeepSeek secret and launches/reuses one interactive OpenCode sandbox; it cannot create a worker-shaped side-by-side sandbox or run a deployment verification on its own. `tests/fixtures/isolation/sbx-interface.sh` only performs a bounded shell-sandbox create/remove cycle.

## Tooling boundary

- Keep this iteration an operator helper: extend `sbx/setup-sbx.sh` with explicit modes/commands or add a sibling helper under `sbx/` for side-by-side lifecycle management. Do not change the control-plane or worker protocol.
- Side-by-side means the operator's development sandbox delegates to the host `sandboxd` daemon through `SBX_DAEMON` (for example `tcp://host.docker.internal:2375`) so attempts create sibling microVMs rather than nested sandboxes. The host daemon and its egress policy remain operator infrastructure.
- The helper creates a sandbox with an explicit name and cleanup trap, maps the workspace as writable, provides private agent-home/tmp writable locations, mounts pinned runtime/toolchain read-only, applies CPU/memory limits and uses only the approved egress destinations for the deployment test. It must print clear prerequisite errors and must not report a pass when `sbx`, `sandboxd` or the image is unavailable.

## Test deployment sequence

1. Verify `sbx version`, `sbx daemon status`, `default-deny-all`, and host-daemon egress policy.
2. Create a uniquely named side-by-side sandbox through the forwarded host daemon.
3. Run the minimal deployment smoke inside/with the sandbox: verify pinned runtime and repository tool access, start or connect to the minimal platform deployment path (PostgreSQL, control plane, worker registration at minimum; or the documented small deployment if supported by the host), and confirm a bounded sandbox preflight/exec/cleanup cycle.
4. Remove the sandbox, assert no leftover sandbox state, and record redacted evidence (no tokens, keys or authorization headers).

## Risks and open research

- The exact sandbox image/template and whether the project flake's pinned OpenCode/runtime is available read-only inside the worker image remains open; this iteration must verify what the selected image provides and record gaps.
- Host daemon forwarding requires an operator-approved TCP bridge and egress policy; the helper must not silently broaden host policy or add permanent global allows.
- A full deployment inside a single sandbox may be limited by nested sandbox/runtime constraints; if so, record the exact boundary and what was verified side-by-side instead of claiming success.

## Evidence

Update `docs/knowledge/sbx-interface.md` or add a dated side-by-side deployment note with commands, versions, observed output, skipped prerequisites, cleanup result and remaining uncertainty.
