# Proposal

## Why

No real Docker Sandboxes deployment path has been verified from the operator environment yet: the manual `sbx/setup-sbx.sh` helper only launches an interactive OpenCode sandbox, while the worker creates confined attempts through the host daemon. Before relying on `sbx` for the first dogfooded change, the operator-side setup must be able to create the same side-by-side sandbox shape and exercise a real test deployment itself.

## What Changes

- Extend the manual `sbx` setup with explicit sandbox lifecycle actions (create, inspect/exec, stop/remove) for side-by-side microVMs that use the host `sandboxd` daemon through `SBX_DAEMON`, instead of only launching the interactive OpenCode sandbox.
- Use the same observable confinement inputs as worker attempts: explicit sandbox name, image/template, writable workspace/agent-home/tmp mounts, read-only pinned runtime/toolchain, resource limits, approved egress, preflight checks and bounded cleanup.
- Run a real minimal test deployment from the manual setup: reachable host daemon, default-deny egress, host-daemon forwarding, sandbox create/exec, platform binary/runtime availability inside the sandbox, bounded attempt/preflight evidence and cleanup of leftover sandboxes.
- Record the verified commands, versions, limitations and deployment evidence in `docs/knowledge/` and update the `sbx/` and deployment runbooks.
- Record any missing capability or product defect as a blocker/issue or follow-up iteration rather than silently weakening isolation checks.

This is an operator tooling and verification iteration. It declares `skip_specs: true` because it adds no product behavior requirement; it proves the existing sandbox contract can be exercised manually.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

None.

## Impact

Affected areas are `sbx/` operator helpers, `tests/fixtures/isolation/`, deployment documentation and knowledge evidence. No control-plane API or schema changes are required unless the verification discovers a defect, which must be reported separately. Human review is required for any deployment evidence that changes the M2 readiness assessment.
