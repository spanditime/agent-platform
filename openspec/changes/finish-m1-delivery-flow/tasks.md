# M0/M1 completion iterations

Each iteration ends with a reviewable result. M0 is the completed foundation; M1 is complete only when one worker-produced commit reaches an observed, human-approved merge. This plan uses the existing `bootstrap-control-plane` and `control-plane-model-catalog` changes; it adds no M2 dependency scheduler or production worker profile.

## 0. M0 evidence and local API foundation

- [x] 0.1 Reconcile the M0 research, pinned flake, migration, Forgejo/runner, and historical OpenCode evidence against the current tree. Correct stale route/runtime descriptions in `docs/architecture/api.md` and the operator walkthrough, keeping historical results labeled as such. Verify `task validate:fast` and record the actual check in this change's `changelog.md`.
- [x] 0.2 Write a disposable local startup walkthrough for PostgreSQL migration, Forgejo and Actions Runner, `AP_DATABASE_URL`, `AP_ADMIN_TOKEN`, control-plane launch, `/readyz`, and a denied admin request. Verify every documented startup command against a fresh fixture and record the result in `changelog.md`. Acceptance: the API starts with n8n absent and a caller can distinguish readiness from authentication failure.
- [x] 0.3 Create a dedicated Forgejo service user and repository-scoped token in the disposable fixture, verify the pinned Forgejo version's token scopes and authenticated Git HTTP clone/fetch/pull/push plus PR API calls, and document token creation, runtime-secret loading, rotation and revocation without recording the token. Acceptance: the same service-user identity can perform required feature-branch operations and PR calls, while protected-branch restrictions remain effective.

## 1. API settings and project registration

- [x] 1.1 Complete and test the loopback `/settings/chatgpt` key and browser sign-in path, including restart persistence, denied access, unusable-key recovery, and a connection status response without tokens. Document the local browser/port-forward step and the opt-in live account check in the walkthrough; run `task validate:postgres` and update `changelog.md`. Acceptance: a configured control plane can use the connection after restart without a key or account token in Git or API reads.
- [x] 1.2 Register one ChatGPT model ID and map the fixture project's `development` workload to it through admin APIs; register that project with its exact stable source commit. Add PostgreSQL checks for unauthorized writes, disabled/missing model, mapping revision and a second project's independent mapping. Document request/response examples and update `changelog.md`. Acceptance: project settings determine the model without worker or task model fields.

## 2. Create and enroll the worker

- [x] 2.1 Exercise admin creation of a pending worker, one-time enrollment, capability validation, a distinct stored worker token, pause/resume, rotation and revocation. Test replay, wrong-worker claims and attempt ownership against PostgreSQL; document runtime secret-file setup and update `changelog.md`. Acceptance: the enrolled identity can claim and an enrollment or revoked token cannot.
- [x] 2.2 Verify the managed-project flake supplies pinned OpenCode and that the disposable worker can launch it with only the claim's model and attempt-scoped inference grant. Add a deterministic successful OpenAI-compatible mock that makes OpenCode edit `agent-result.txt`; capture exact baseline, executable version and changed file, and assert secrets are absent from result/logs. Run the worker fixture and `nix flake check path:.`, then update `changelog.md`. Acceptance: the worker finishes a real local OpenCode turn and produces a Git commit through its own path; a mock failure remains a separate negative test.
- [x] 2.3 Add a control-plane-brokered, attempt-scoped Git credential path for the claimed worker, backed by the dedicated Forgejo user token in a control-plane runtime secret. Verify clone/fetch/pull and feature-branch push work without exposing the long-lived token in the claim, Git remote URL/config, process arguments, logs or result; reject wrong worker, expired lease, wrong repository and protected-branch push. Set and test the service user's commit author/committer identity separately. Run `task validate:postgres` and the Forgejo fixture, then update `changelog.md`. Acceptance: all worker Git network operations authenticate as the dedicated user while the worker only holds its bounded grant.

## 3. Submit and execute one bootstrap task

- [x] 3.1 Submit an API task with `bootstrap: true`, exact source commit, `workloadKind: development` and no provider fields. Verify the ready job, worker claim, pinned model/mapping revision, heartbeat, fenced completion and restart recovery in PostgreSQL; document the request in the walkthrough and update `changelog.md`. Acceptance: one job ID links submission and the completed attempt; a stale or cross-worker completion fails. This is M1 bootstrap submission, not M2 continuous scheduling.
- [x] 3.2 Join the successful OpenCode worker fixture to the Forgejo fixture so the worker, using the attempt-scoped Git credential, clones/fetches the exact baseline, commits as the configured Forgejo service user, and pushes `ap-<jobId>` at the recorded `headCommit`. Verify branch contents, commit author/committer, Forgejo push identity and recorded attempt head match, with no fixture-side commit or direct completion substitution. Run `task validate:integration` and update `changelog.md`. Acceptance: the same job has a worker-produced branch eligible for publication.

## 4. Get the PR and observe delivery

- [x] 4.1 Publish the worker-produced exact head via `POST /v1/jobs/{id}/publish` using the dedicated Forgejo service-user token and verify one draft PR exists after repeated publication and a control-plane restart. Test wrong head, missing branch protection and unavailable/rotated token rejection; document the API call and PR link lookup in the walkthrough, run the Forgejo fixture, and update `changelog.md`. Acceptance: the control plane, not the worker, owns PR publication under the configured Forgejo identity.
- [x] 4.2 Run independent Forgejo Actions on that PR, record a human approval for the exact head, and reconcile before and after the human-authorized merge. Test failing/missing CI, duplicate webhook, stale approval, unauthorized merge and repeated reconciliation. Run `task validate:full` and update `changelog.md`. Acceptance: the same job remains undelivered until the merge is observed, then reaches `merged`; worker output alone cannot satisfy CI or approval.

## 5. M1 evidence and review

- [x] 5.1 Produce one redacted evidence record linking project/source SHA, task revision, job ID, worker ID, attempt/fencing token, model and mapping revisions, OpenCode version, Forgejo service-user identity, pushed head, PR number, independent CI status, reviewer approval and observed merge. Run `task validate:full`, `nix flake check path:.`, and `git diff --check`; list any skipped live-provider and production-isolation checks in `changelog.md`. Acceptance: a reviewer can trace the complete API-to-PR path without secrets.
- [x] 5.2 Reconcile M1 roadmap status and the affected proposal/changelog language from that evidence, preserving M0 as completed and the deployment worker as disabled. Verify `task validate:project` and `task validate:specs`; submit the material status and architecture changes for human Git review. Acceptance: the roadmap does not claim delivery before the integrated worker-to-PR fixture and review are complete.

## Workflow follow-up

- Obtain independent validation and human Git review before accepting the M1 status change or enabling a deployment worker.
- After accepted behavior is reviewed, synchronize relevant specs and archive completed changes with their changelogs.
