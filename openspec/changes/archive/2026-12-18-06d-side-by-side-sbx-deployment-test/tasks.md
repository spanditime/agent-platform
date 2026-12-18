# Tasks

## 1. Manual side-by-side sbx helper

- [x] 1.1 Extend `sbx/setup-sbx.sh` (or add a sibling helper under `sbx/`) with explicit lifecycle actions to create, inspect/exec, stop and remove a named side-by-side sandbox through the host daemon, while preserving the existing interactive OpenCode setup.
- [x] 1.2 Make the helper use the worker-observable confinement shape: explicit image/template, writable workspace/agent-home/tmp mounts, read-only runtime/toolchain, resource limits, approved egress and bounded cleanup; fail clearly when `sbx`, `sandboxd` or the image is missing.
- [x] 1.3 Document host-daemon forwarding prerequisites (`SBX_DAEMON`, operator TCP bridge, host egress policy) in `sbx/README.md` and the deployment runbook without weakening default-deny policy.

## 2. Test deployment

- [x] 2.1 On the host verify `sbx daemon status`, `default-deny-all`, host-daemon egress policy and run `tests/fixtures/isolation/sbx-interface.sh`.
- [x] 2.2 Use the manual helper to create a side-by-side sandbox, execute a minimal platform deployment smoke (pinned runtime/tool access, database/control-plane/worker startup or documented minimal equivalent), and confirm a bounded preflight/exec/cleanup cycle.
- [x] 2.3 Remove the test sandbox and confirm no leftover sandbox names or resources remain.

## 3. Evidence and handoff

- [x] 3.1 Record dated redacted evidence (versions, commands, observed results, cleanup, skipped prerequisites and limitations) in `docs/knowledge/` and update the operator/deployment docs.
- [x] 3.2 Run `task validate:fast` and `git diff --check`; update `changelog.md` with actual results, skips and material limitations.
- [x] 3.3 Report any discovered product defect or missing capability as a blocker/issue or follow-up change rather than weakening isolation checks; submit for human Git review.

## Workflow follow-up

- Keep the generated sandbox names operator-scoped and cleaned up on exit/failure.
- Archive only after evidence review and human Git review.
