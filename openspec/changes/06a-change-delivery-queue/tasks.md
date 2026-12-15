# Tasks

## 1. Projections and parsing

- [ ] 1.1 Add rebuildable `project_changes`, `project_tasks`, `project_blockers` and `delivery_queue` tables keyed by project and source revision. Add migrations and PostgreSQL tests for rebuild, source revision changes and duplicate scans; update `docs/architecture/domain-and-persistence.md` and `changelog.md`.
- [ ] 1.2 Implement a stable-branch scanner that reads `project.yaml` and active numbered changes, excludes `archive/`, and parses proposal/specs/design/tasks. Record parse errors as blockers. Add fixtures for complete, incomplete, malformed and archived changes.
- [ ] 1.3 Parse task checkboxes, acceptance criteria, dependencies and conflict keys without executing repository code. Add tests for nested lists, unknown metadata and malformed checkboxes.

## 2. Readiness and blockers

- [ ] 2.1 Implement the readiness contract: approved plan, remaining tasks, delivered dependencies, no conflict, compatible role/model and available secrets/environment. Record the first failed condition as the blocking reason.
- [ ] 2.2 Implement blocker creation, deduplication, resolution and rescan behavior for missing artifacts, unresolved questions, failed dependencies, capability gaps, failing validation and review changes. Add tests for repeated scans and human resolution.
- [ ] 2.3 Expose queue/readiness/blocker reads through the API and admin console. Show why each change is not running without secrets.

## 3. Delivery loop and continuation

- [ ] 3.1 Create jobs from eligible tasks through the existing task/job path and deterministic scheduler. Respect project concurrency, conflict keys and policy. Add tests for two independent changes and a blocked dependent change.
- [ ] 3.2 After publication, observe independent CI and human approval for the exact head. Merge through an authorized identity or observe a human merge; never self-approve or auto-merge without approval.
- [ ] 3.3 On merge, record delivery, rescan the stable branch and select the next eligible change. Add an end-to-end fixture with two sequential changes.
- [ ] 3.4 Implement idempotency for scans, jobs, webhooks and merge reconciliation. Test duplicate scans, duplicate merge events and a crash between external merge and DB commit.

## 4. Failure and policy

- [ ] 4.1 Stop the affected change on failed validation, failed CI, missing approval, moved head, policy denial or unresolved blocker. Do not skip silently to an unrelated change.
- [ ] 4.2 Ensure the queue cannot modify protected paths, create human approval or bypass branch protection. Add negative tests.

## 5. Verification and handoff

- [ ] 5.1 Add fixtures for a complete change, missing plan, blocked dependency, incompatible model, duplicate webhook and post-merge continuation.
- [ ] 5.2 Run `task validate:fast`, `task validate:postgres` and relevant Forgejo fixtures; update `changelog.md` with actual results and material limitations.
- [ ] 5.3 Record the plan-approval marker, concurrency policy, merge identity and blocker schema in an ADR.

## Workflow follow-up

- Obtain human Git review of the discovery/readiness contract and merge boundary before implementation.
- After implementation, independent validation and human review, sync accepted behavior and archive this change with its changelog.
