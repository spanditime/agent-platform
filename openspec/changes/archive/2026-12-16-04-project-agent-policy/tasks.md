# Tasks

## 1. Role and model schemas

- [x] 1.1 Extend the role schema and all `.agents/roles/*.yaml` files with required model capabilities, allowed write scopes and protected paths. Add `.agent-platform/agents.yml` with a versioned schema for runtime, isolation profile, role capabilities and protected paths. Update `project.yaml` and the JSON Schema; add validation tests for unknown capabilities, missing scopes, traversal paths and unsupported runtime profile. Update `changelog.md`.
- [x] 1.2 Add model capability records and revisions to the catalog API and storage. Validate capability names, expose metadata-only reads and update the admin console. Add create/update/disable and unauthorized-write tests.
- [x] 1.3 Add a repository-owned protected-path hook or CI check for `.agent-platform/agents.yml`, role files, accepted specs, roadmap and policy. Verify the hook rejects a protected-path change independently of the worker guard.

## 2. Claim-time enforcement

- [x] 2.1 Parse and store role requirements and `.agent-platform/agents.yml` at project registration or change import. Reject malformed roles or policy with an actionable issue and no usable record. Update `docs/product/project-contract.md` and the API contract.
- [x] 2.2 Resolve task role, mapping, model and capability revisions transactionally during claim. Block the claim and create a task issue when the model is missing a required capability or the mapping/role is unavailable. Test compatible, incompatible, disabled and changed-after-claim cases.

## 3. Protected-path write guard

- [x] 3.1 Implement a changed-path guard in the worker or control-plane completion path that compares the attempt diff against allowed and protected scopes, including normalized and symlink-resolved paths. Stop publication and record a spec issue for a protected-path change.
- [x] 3.2 Ensure an approved change can explicitly authorize named protected paths and revisions without granting a blanket exception. Add tests for code-only changes, spec edits, roadmap edits, policy edits and an authorized update.

## 4. Issue lifecycle and UI

- [x] 4.1 Persist task and spec issues with stable IDs, severity, evidence, affected task/capability and resolution state. Add list/detail/resolve API operations with authorization and PostgreSQL tests.
- [x] 4.2 Surface open issues in the setup console and task/job views. Ensure issues survive restart and are idempotent by issue key. Add a redaction test for evidence references.

## 5. Verification and handoff

- [x] 5.1 Add a fixture where a coding model is offered an incompatible model, and another where it attempts a protected-path edit; verify both stop with issues and no publication.
- [x] 5.2 Run `task validate:fast`, `task validate:postgres` and the relevant fixture; update `changelog.md` with actual results and material limitations.

## Workflow follow-up

- Obtain human Git review of the capability vocabulary and protected-path boundary before implementation.
- After implementation, independent validation and human review, sync accepted behavior and archive this change with its changelog.
