# Proposal

## Why

M1 proved the delivery path with a disposable fixture repository, but the platform has not delivered a real change in this repository. Dogfooding is a validation and evidence exercise, not a new product capability: it proves that the product capabilities in iterations 01–06 and 10 work together on a real project.

## What Changes

- Use this repository as the first managed project at an exact stable revision, with its manifest, roles, `.agent-platform/agents.yml`, OpenSpec knowledge and Taskfile validation commands.
- Verify the existing NixOS modules with a minimal deployment and record the operator runbook; the Forgejo, runner, branch-protection and credential infrastructure itself is provisioned externally and arrives separately.
- Let the change-delivery queue from `06a-change-delivery-queue` discover one real approved active change, index its tasks and blockers, create a job and drive the existing worker/PR/CI/review/merge path.
- Select one real, bounded change from the backlog after the enablers are accepted. The change MUST be useful on its own, not a fixture or synthetic demonstration.
- Record a redacted evidence trace linking project revision, change, task, job, worker, attempt, role, model/capability, isolation policy, PR, CI, review and merge.
- Record every missing capability discovered during the run as a task or spec issue rather than editing accepted requirements inside the dogfooding task.
- Stop and report a blocker when the queue cannot discover, approve, execute, review or merge the selected change.

This is a non-spec validation iteration. It declares `skip_specs: true` and adds no product requirements. It depends on the numbered product iterations plus `06d-side-by-side-sbx-deployment-test`, `06e-sbx-in-sbx-test-deployment` and `06f-project-sbx-cli-manual-sessions`, and must not start before they are implemented and reviewed.

## Capabilities

None. This iteration validates existing and proposed product capabilities and records evidence; it adds no behavioral requirements.

## Impact

Affected areas are the operator walkthrough, the change-delivery queue evidence and the roadmap. It requires human approval of the selected change and human merge authorization. Source targets: `docs/product/roadmap.yaml` M2/M3, `docs/product/governance.md` (platform registered as a project), and `docs/governance/policy.yaml` GOV-004/GOV-005/GOV-012.
