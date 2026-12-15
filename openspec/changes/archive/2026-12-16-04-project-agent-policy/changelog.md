# Implementation changelog

Records completed work on this change. Planned work remains in `tasks.md`.

## 2026-12-16 — Project agent policy, capabilities, write guard and issues

- Extended all `.agents/roles/*.yaml` documents with fixed-vocabulary `capabilities.requiredModel`, explicit `writeScopes.allowed` and `writeScopes.protected`; read-only roles declare no allowed paths. These role files are the single source of truth for capabilities, write/protected scopes and read-only status. Added versioned `.agent-platform/agents.yml` covering runtime/version/isolation profile, workload-to-role mapping, per-role tools, named secret references and work/sandbox policies (plus optional additive project-wide protected paths); duplicate role capability/scope fields in the policy are rejected to prevent drift. Added JSON Schemas `contracts/role/schema.json` and `contracts/agent-policy/schema.json`; `scripts/validate-project.mjs` and `task validate:contracts` validate the repository documents.
- Added migration `000007_project_agent_policy`: `model_capabilities` plus `model_catalog.capability_revision`, `project_agent_policies`, `project_roles`, attempt-pinned role/policy/capability revisions, role snapshot, protected-path authorizations and `issues` with unique idempotent issue keys. Updated `scripts/validate-migrations.sh` for 23 tables.
- Model catalog create/update/list now store and expose metadata-only capability arrays and revisions; unknown capability names are rejected, empty/omitted capabilities are capability-unknown and cannot satisfy required capabilities. Updated the admin console model controls and capability display.
- Project registration accepts repository `roles` and `agentPolicy` snapshots (raw YAML/JSON), validates them atomically and rejects malformed roles/policies, unknown capabilities or roles, traversal/absolute paths, missing scopes and unsupported isolation profiles with actionable `error`/`detail` responses and no project record.
- Claim resolution loads the project policy and role, pins role/model capability/project policy revisions and immutable snapshots, validates task/role protected-path authorizations, and returns `409` with an `issueId` for missing policy, missing role, missing/disabled mapping or capability mismatch. Jobs with open issues are skipped until an issue is resolved; repeated mismatches reopen the same stable issue key without duplicates.
- Added the shared domain path guard with normalized path matching and symlink-resolved worker checks. The worker refuses publication before commit/push when changed paths violate protected or allowed scopes; the completion path independently evaluates reported changed paths, fails/blocks the attempt and records idempotent spec/task issues. Task authorizations name exact paths and must match the task `sourceCommit`; globs and stale revisions are rejected.
- Added issue lifecycle APIs `GET /v1/issues`, `GET /v1/issues/{id}` and `POST /v1/issues/{id}/resolve` with admin authorization and session CSRF on resolve, resolution metadata, task/job/setup-status issue surfacing, console open-issues section and evidence without credential values.
- Added repository-owned `scripts/check-protected-paths.sh` with a disposable Git test (`scripts/test-protected-paths-hook.sh`) proving independent rejection of protected edits and acceptance of code-only or explicitly authorized edits.
- Added fixture helper `scripts/fixture-agent-policy.mjs` and fixture `scripts/test-agent-policy-fixture.sh` proving an incompatible coding model blocks with a task issue and no attempt, and a protected-path edit stops with a spec issue and no publication. Updated worker, DeepSeek and Forgejo fixtures for capability-bearing models and registered agent policy.
- Updated OpenAPI, project contract, API and domain persistence docs and the admin console.

Validation actually run:
- `nix develop -c task validate:fast` passed (project contract, OpenSpec changes, JSON/OpenAPI schemas, role/policy schemas, protected-path hook test, Go tests and `go vet`).
- `nix develop -c bash scripts/validate-migrations.sh` passed (23 tables).
- `nix develop -c task validate:postgres` passed (local startup plus all PostgreSQL tests including new policy/capability/guard/issue cases).
- `nix develop -c bash scripts/test-worker-fixture.sh` passed.
- `nix develop -c bash scripts/test-agent-policy-fixture.sh` passed.
- `nix develop -c bash scripts/test-deepseek-worker-fixture.sh` passed.
- `nix develop -c bash tests/fixtures/forgejo/m1-runner.sh` passed.
- `bash -n` on modified shell scripts and `git diff --check` passed.

Material limitations and follow-up:
- The policy snapshot is supplied with project registration from the repository revision; Git/Nix change-import automation is not yet implemented in this bootstrap API.
- Role secret references and declared tools are validated, stored and pinned in claims; short-lived secret resolution and provider-specific tool enforcement remain follow-on work (secret broker and sandbox/runtime iterations).
- The worker symlink check evaluates the local checkout; the control-plane completion guard independently evaluates normalized reported paths and does not inspect a remote filesystem.
- Human Git review of the capability vocabulary, policy schema and protected-path boundary, independent validation and OpenSpec archive/spec sync remain required.

## 2026-12-16 — Archived after human Git merge

- Merged into `main` (PR #6) and synced `role-model-policy` requirements into `openspec/specs/`. Archived as `openspec/changes/archive/2026-12-16-04-project-agent-policy/`.
