# Implementation changelog

Records actual work and readiness evidence. Planned work remains in `tasks.md`.
This is a validation iteration; no product requirements are added.

## 2026-12-26 — Enablers for first in-use/dogfooding run

Completed enablers and evidence:

- Real OpenCode + live DeepSeek validation (`scripts/test-real-deepseek-worker.sh`, `scripts/test-real-deepseek-worker.sh` uses `deepseek-flash` with low reasoning via `AP_OPENCODE_REASONING_EFFORT`): worker→OpenCode 2.4.1→control-plane loopback inference proxy→`https://api.deepseek.com` completed with a real commit and no credential leakage. Evidence: `docs/knowledge/real-open-code-deepseek-validation.md`.
- Continuous scheduling (`14-continuous-scheduling`): dependency-DAG cycle/missing rejection, per-project/global quotas with reserved capacity and fairness dispatch, administrator cancellation with stale-fencing rejection, bounded transient retry and permanent escalation, optional credential-free n8n feedback; PostgreSQL/API tests and validation passed.
- Manual-development CLI and sessions (`06f` core): migration `000013`, project-scoped manual credentials (hash/rotate/revoke/audit, non-admin/non-approval), connection selection (reuse vs separate), persisted manual sessions/events, short-lived inference and feature-branch Git grants, admin console controls, `cmd/agent-platform` CLI, and DB/CLI tests.
- Interactive `sbx login` flow: worker health probe (`sbx diagnose --format json`) reports `sandboxLoginRequired`; setup checklist + Workers panel notify the operator; console "Start interactive sbx login" triggers worker `sbx login` device-code flow and displays URL/code until authenticated. Migration `000014`; fixture `tests/fixtures/sandbox-login/login-flow.sh` passed in `validate:integration`.
- Sandbox-in-sandbox harness `scripts/sbx-in-sbx-deployment.sh` (`task validate:sbx-deployment`) with explicit skip behavior; `sbx-interface.sh` now skips cleanly when Docker Sandboxes is not signed in. Compose stack with Forgejo runner verified (`Compose probe suite passed`; Forgejo Runner workflow probe passed). Evidence: `docs/knowledge/sbx-in-sbx-deployment.md`.
- NixOS packaging/modules verified: fixed stale Go `vendorHash` and added `git` test input in `nix/packages/*.nix`; `nix flake check path:.` passed (all checks). Deployment/operator runbook recorded: `docs/knowledge/nixos-deployment-runbook.md` (modules, environment files, worker token, external Forgejo/runner/branch-protection provisioning, interactive sbx login).
- Self-registration readiness test `TestPostgresDogfoodingSelfRegistrationAndActiveChangeDiscovery`: registers the real `project.yaml`, `.agent-platform/agents.yml` and `.agents/roles/*.yaml`, scans the repository's actual active OpenSpec changes at an exact revision, and verifies every unapproved change is blocked with `plan-unapproved` blockers and no jobs are created (real sandbox profile parses).

- NixOS deployment validation and real Forgejo provisioning: added `deploy/nixos/agent-platform-host.nix` (PostgreSQL, migrations, Forgejo, Actions runner, control plane, worker) and `nixosConfigurations.agent-platform-minimal`; built the full minimal NixOS toplevel and verified generated units; added worker/control-plane module options (`user`, `protectHome`, `extraEnvironment`, runtime `environmentFile` strings); added `scripts/nixos-service-smoke.sh` (`task validate:nixos-deployment`) running Nix-built binaries with module-like env/state against disposable PostgreSQL; added `scripts/provision-forgejo-repo.sh` + `tests/fixtures/forgejo/provision-dogfood-repo.sh` and dedicated `tests/fixtures/dogfood-repo/` for real-forgejo test-repo provisioning (verified against Forgejo 17.0.2); documented in `docs/knowledge/nixos-deployment-runbook.md` and `docs/knowledge/forgejo-real-repo-setup.md`.

Validation actually run on 2026-12-26:

- `go test ./...`, `go vet ./...` — passed.
- `bash scripts/validate-migrations.sh` — passed (46 application tables).
- `bash scripts/test-postgres.sh` — passed all `TestPostgres*` suites; coverage gate 68.93% (>= 68.33% baseline).
- `task validate:fast` — passed.
- `task validate:integration` — passed (including the new interactive sbx login fixture; `sbx-interface.sh` skipped cleanly because the host Docker Sandboxes daemon is not signed in).
- `bash tests/compose/run.sh --with-runner` — passed.
- `nix flake check path:.` — passed.
- `bash scripts/sbx-in-sbx-deployment.sh --check` — `SKIPPED (not run): sibling sandbox creation unavailable: error: not signed in to Docker` (prerequisite not met).

Selected dogfooding target candidate: `16-local-git-queue-source` (explicit
read-only local/bare-Git queue source). Proposal, spec delta
(`REQ-QUE-009`/`REQ-QUE-010`), design and tasks were created on 2026-12-26;
`plan-approval.yaml` and the exact baseline revision must be supplied by the
human sponsor, and the change is intentionally not implemented yet so the
platform can deliver it during the 07 run.

Readiness blockers for the dogfooding run itself (not self-approvable):

- The readiness check in task 1.1 remains open: `06e` full sibling-microVM validation and `06f` agent-validation tasks require a signed-in host Docker Sandboxes daemon (`sbx login`) and the externally provisioned Forgejo/Actions runner host; neither is available in this environment.
- Task 1.2 requires the human sponsor to select one real bounded change and commit a human-authored `plan-approval.yaml`; no active change currently has an approval marker, so the scanner correctly reports `plan-unapproved` for all of them.
- Tasks 3.x–5.x require human approval/merge authorization and a real Forgejo project/runner, which the agent cannot supply or self-approve (GOV-002/GOV-004/GOV-005/GOV-012).
