# Proposal

## Why

M1 proved the delivery path with a disposable fixture repository. The platform still has not delivered a real change in this repository, so its own operating model, roles, specs and validation commands remain unproven against real work. The fastest way to find the missing operational pieces is to make this repository the first managed project and finish one real change through the platform.

## What Changes

- Register this repository as the first managed project at an exact stable revision, using its `project.yaml`, `.agents/roles/`, `.agent-platform/agents.yml`, OpenSpec specs and Taskfile validation commands.
- Select one real, bounded change from the M2 backlog after the admin console, worker UUID/token registration, confined execution, project agent policy and project bot identity proposals are accepted. The change MUST be useful on its own, not a fixture or a synthetic demonstration.
- Run that change through the control plane: submit or import the approved task, let the self-registered worker claim it under the confined profile, enforce the coding role and model capability, run project-pinned OpenCode, publish a PR, run independent Forgejo Actions, obtain human review and observe the merge.
- Keep the setup and worker credentials distinct and outside the repository. Keep the deployment worker disabled unless a separate production profile is approved.
- Record a redacted evidence trace linking project revision, task revision, job, worker, attempt, model, role, isolation policy, PR, CI, review and merge.
- Record every missing capability discovered during the run as a task or spec issue rather than editing accepted requirements inside the dogfooding task.

This proposal is planning only. It depends on the operational enablers and must not start before they are implemented and reviewed. The real change is selected later by a human from the approved backlog.

## Capabilities

### New Capabilities

- `dogfooding`: first real self-managed change through the platform, with evidence, human review and stop conditions.

### Modified Capabilities

None. Existing delivery, worker and integration requirements remain authoritative.

## Impact

Affected areas are project registration, task selection, the deployment/worker profile, role and model configuration, the operator walkthrough, and the roadmap evidence. It requires human approval of the selected change and human merge authorization. Source targets: `docs/product/roadmap.yaml` M2 and M8, `docs/product/governance.md` (platform registered as a project), `docs/architecture/execution-and-integration.md`, and `docs/governance/policy.yaml` GOV-004/GOV-005/GOV-012.
