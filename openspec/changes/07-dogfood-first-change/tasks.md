# Tasks

## 1. Readiness and selection

- [ ] 1.1 Confirm the operator setup, worker self-registration, confined execution and role/model enforcement changes are implemented, reviewed and archived. Record any missing enabler as a blocker and do not start the run.
- [ ] 1.2 Select one real bounded change from the M2 backlog with the human sponsor. Record its change ID, baseline revision, acceptance criteria, validation commands and why it is not a fixture. Add the selection to the change `changelog.md`.

## 2. Installation and project registration

- [ ] 2.1 Complete the setup-console sequence on a clean database. Use distinct administrator, integration, encryption, provider, Forgejo and worker credentials. Record each verified step and any skipped external check.
- [ ] 2.2 Register this repository at the exact stable revision with its manifest, developer role, coding-capable model mapping and confined worker profile. Verify the parsed role and capabilities and that the project knowledge remains Git-owned.

## 3. Worker and execution

- [ ] 3.1 Start the worker without a pre-issued identity, observe its pending join request, approve it and verify it claims only after approval. Confirm the worker credential remains outside the repository and logs.
- [ ] 3.2 Submit the approved task and verify the claim pins the role, model/capability, isolation profile and baseline. Confirm the confined workspace and process policy before OpenCode starts.
- [ ] 3.3 Observe the attempt through completion: OpenCode execution, changed-path guard, commit, feature-branch push and attempt result. Verify a blocked path or capability mismatch stops the attempt with an issue in a separate negative test.

## 4. Integration and evidence

- [ ] 4.1 Publish the exact head, observe independent Forgejo Actions, record human review for that head and reconcile to an observed merge. Verify the job remains undelivered until the merge is observed.
- [ ] 4.2 Produce a redacted evidence record linking project/source revision, task revision, job, worker, attempt/fencing token, role, model/capability revision, isolation profile/policy, pushed head, PR, CI, review and merge. List skipped live-provider or production checks.
- [ ] 4.3 Update the M2 roadmap status and the operator walkthrough from the evidence. Do not mark M8 dogfooding complete from one change; record what this run proves and what remains.

## 5. Verification and handoff

- [ ] 5.1 Run `task validate:full`, `nix flake check path:.` and `git diff --check`; update the change `changelog.md` with actual results, skips and material limitations.
- [ ] 5.2 Submit the roadmap and evidence changes for human Git review. The agent and platform do not approve or merge their own integration.

## Workflow follow-up

- Obtain human approval of the selected change before execution and human merge authorization for the reviewed head.
- After implementation, independent validation and human review, sync accepted behavior and archive this change with its changelog.
