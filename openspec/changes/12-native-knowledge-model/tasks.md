# Tasks

## 1. Schema and contract

- [ ] 1.1 Define the native knowledge schema (spec, task, roadmap, role, lesson, finding, log) with stable IDs, state and provenance. Publish it as a JSON Schema under `contracts/`.
- [ ] 1.2 Define the in-repo representation and the `specificationProvider` boundary in `project.yaml` and `docs/product/project-contract.md`.

## 2. Indexing and projection

- [ ] 2.1 Implement the rebuildable projection from stable Git revisions; add a rebuild-idempotence test (delete + re-index yields identical records).
- [ ] 2.2 Implement the OpenSpec adapter: map `openspec/specs/` and `openspec/changes/` into native records, including change task state and `changelog.md` progress.
- [ ] 2.3 Validate records before indexing; report invalid records as blockers with source and reason (never silent drop).

## 3. Retrieval interface

- [ ] 3.1 Implement query by entity type, state and requirement ID, returning provenance and source revision.
- [ ] 3.2 Wire agent guidance lookup into the tier-one question-resolution path (`08-planning-review-agents`).
- [ ] 3.3 Enforce secret redaction on responses and logs; add negative tests that no credential or token is ever returned.

## 4. Web UI task-state view

- [ ] 4.1 Derive and display task state (planned/stalled/in-progress) from roadmap, changes and changelogs, with a stale-projection indicator.

## 5. Verification and handoff

- [ ] 5.1 Add fixtures for a valid project, an invalid record, a provider failure, rebuild idempotence and secret redaction.
- [ ] 5.2 Run `task validate:fast`, `task validate:postgres` and the knowledge fixtures; update `changelog.md` with actual results and material limitations.
- [ ] 5.3 Update `docs/product/roadmap.yaml` (M3 references) and submit for human Git review.

## Workflow follow-up

- Obtain human Git review of the knowledge schema, the OpenSpec adapter boundary and the retrieval surface before implementation.
- After implementation, independent validation and human review, sync accepted behavior and archive this change with its changelog.
