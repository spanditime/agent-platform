# Tasks

## 1. Readiness and selection

- [ ] 1.1 Confirm iterations 01–06, 10, 11, 13 and 06d–06f are implemented, reviewed and archived. Record any missing enabler as a blocker and do not start the run.
- [ ] 1.2 Select one real bounded change with the human sponsor and record its change ID, baseline revision, acceptance criteria, validation commands and why it is not a fixture.

## 2. Installation and project registration

- [ ] 2.1 Verify the existing NixOS modules (`nixosModules.control-plane` and `nixosModules.agent-worker`) with a minimal deployment (`nix flake check` plus a real minimal host), and record the operator runbook for the Forgejo/runner/branch-protection/credentials infrastructure that is provisioned externally.
- [ ] 2.2 Complete first boot and the admin console sequence on a clean database with distinct administrator, integration, encryption, provider, Forgejo, worker and bot credentials.
- [ ] 2.3 Register this repository at the exact stable revision with its manifest, `.agent-platform/agents.yml`, developer role, coding-capable model mapping and confined worker profile.
- [ ] 2.4 Create a worker UUID/token, start the worker, activate it and verify it claims only after activation. Confirm the token remains outside the repository and logs.
- [ ] 2.5 Create a project bot identity/API key and verify it can create a request, push a feature branch and comment but cannot approve or merge.

## 3. Queue discovery and execution

- [ ] 3.1 Run the queue scan against `main` and verify it discovers the selected active change, indexes its tasks and blockers, and explains eligibility.
- [ ] 3.2 Confirm the plan is human-approved and no blocker applies; let the queue create the job.
- [ ] 3.3 Observe the claim and confined attempt through completion: pinned role/model/isolation revisions, changed-path guard, commit and feature-branch push. Verify a blocked path or capability mismatch stops with an issue in a separate negative test.

## 4. Integration, continuation and evidence

- [ ] 4.1 Publish the exact head, observe independent Forgejo Actions, record human review for that head and reconcile to an observed or authorized merge.
- [ ] 4.2 Confirm the queue rescans after merge, marks the task delivered and selects the next eligible change or stops with a reason.
- [ ] 4.3 Produce a redacted evidence record linking project/source revision, change, task, job, worker, attempt/fencing token, role, model/capability revision, isolation profile/policy, pushed head, PR, CI, review, merge and the next queue decision.
- [ ] 4.4 Update the M2/M3 roadmap and operator walkthrough from the evidence. Do not mark M8 dogfooding complete from one change.

## 5. Verification and handoff

- [ ] 5.1 Run `task validate:full`, `nix flake check path:.` and `git diff --check`; update `changelog.md` with actual results, skips and material limitations.
- [ ] 5.2 Submit the roadmap and evidence changes for human Git review. The agent and platform do not approve or merge their own integration.

## Workflow follow-up

- Obtain human approval of the selected change before execution and human merge authorization for the reviewed head.
- After validation and human review, archive this iteration with its changelog and evidence.
