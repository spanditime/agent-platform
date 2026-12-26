# Tasks

## 1. Project source selection

- [ ] 1.1 Add migration `000015_local_git_queue_source` adding `projects.queue_source` with default `forgejo` and allowed values `forgejo`/`local-git`, and update migration validation expectations if needed.
- [ ] 1.2 Extend project registration/list/get API and `contracts/openapi.yaml` with explicit `queueSource`, defaulting omitted input to `forgejo`; reject unknown values and reject non-local repository URLs for `local-git`. Add API unit/PostgreSQL tests for defaults, validation errors and persisted/reported values.

## 2. Read-only local Git queue source

- [ ] 2.1 Implement the local/bare-Git read-only `queueSource` adapter (`StableRevision`, `ListDir`, `ReadFile`) using fixed git argument arrays with strict repository/ref/path validation, deterministic sorted directory entries and exact-revision reads; fail closed on missing refs/paths and traversal.
- [ ] 2.2 Add adapter unit tests using disposable bare Git repositories covering branch resolution, nested directories, entry types, missing file/path, invalid revision/traversal and bare vs worktree conformance.

## 3. Control-plane wiring and boundary

- [ ] 3.1 Select the queue source per project for scans, post-merge rescans and manual exact-revision `project.yaml` profile resolution while preserving the test-injected source override and existing Forgejo behavior.
- [ ] 3.2 Add PostgreSQL integration coverage registering a `queueSource: local-git` project against a temporary bare repository: scan exact revision, discover approved/unapproved changes, tasks and blockers, dispatch eligibility, and verify the read-only boundary (no Forgejo publication/merge authority).
- [ ] 3.3 Update project contract/API/capability docs and add a dated knowledge note with tested Git version, fixture commands and local/CI usage limits.

## 4. Verification and handoff

- [ ] 4.1 Run `task validate:fast`, `task validate:migrations`, `task validate:postgres`, `nix flake check path:.` and `git diff --check`; update `changelog.md` with actual results, skips and material limitations.
- [ ] 4.2 Sync accepted behavior into `openspec/specs/change-delivery-queue/spec.md` and submit the change plus evidence for human Git review; the agent does not approve or merge its own integration.

## Workflow follow-up

- Obtain human approval (human-authored `plan-approval.yaml`) of the selected baseline revision and change before queue execution.
- After implementation, independent validation and human review, archive this iteration with its changelog.
