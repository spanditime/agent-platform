# Tasks

## 1. Harness and prerequisites

- [ ] 1.0 Track the security follow-up from `06d`/`06g`: as soon as Docker Sandboxes supports VM-in-VM/nested sandboxing, migrate to it and remove the temporary host `sbx` CLI/socket/auth mounts and wrapper instead of giving sandboxes access to the host `sbx` daemon.
- [ ] 1.1 Confirm `06d-side-by-side-sbx-deployment-test` and `06g-project-sandbox-kit-profile` are implemented and their sandbox interfaces are available; record any prerequisite gap as a blocker.
- [ ] 1.2 Add a reproducible sandbox-in-sandbox deployment harness/script and runbook that verifies `SBX_DAEMON` host-daemon forwarding and deploys PostgreSQL, control plane, Forgejo, Actions runner, mock/local-compatible inference and an agent worker for a small synthetic test repository.
- [ ] 1.3 Seed the simple test repository with `project.yaml`, `.agent-platform/agents.yml`, roles, one approved bounded change, branch protection and a real CI workflow; pin Forgejo/runner/image versions and keep credentials disposable and redacted.

## 2. Deployment and positive flow

- [ ] 2.1 From inside the development sandbox, run the harness with host-daemon forwarding: verify Forgejo/runner/control-plane health, worker registration while pending, activation, claim and confined sibling microVM launch with recorded isolation evidence.
- [ ] 2.2 Observe the worker publish a branch and pull request for the small test repository, independent CI success, human approval for the exact head, merge/reconcile and queue continuation/stop reason.
- [ ] 2.3 Have an agent inside the sandbox execute or re-run the documented deployment validation after `06d` confirms side-by-side sandbox creation; capture the agent session evidence and any failed operator steps.

## 3. Negative paths and cleanup

- [ ] 3.1 Verify stale token/fencing rejection, missing/failed CI refusal, protected-path/capability mismatch refusal and cleanup on failure/cancellation in the sbx-in-sbx deployment shape.
- [ ] 3.2 Confirm teardown removes containers, sibling sandboxes and temporary state without leaking credentials in logs or evidence.

## 4. Evidence and handoff

- [ ] 4.1 Record dated redacted evidence, versions, commands, prerequisites, skips and material limitations in `docs/knowledge/` and update the deployment/operator docs.
- [ ] 4.2 Report every discovered product defect or missing capability as a blocker/issue or separate proposed change; do not weaken accepted checks to pass.
- [ ] 4.3 Run `task validate:fast` (and any available deployment validation target), update `changelog.md` with actual results, and submit for human Git review.

## Workflow follow-up

- Use only disposable fixtures and explicit human approval for integration evidence.
- Archive after evidence review and human Git review.
