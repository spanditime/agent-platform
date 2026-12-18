# Tasks

## 1. Session control

- [x] 1.1 Implement worker-owned session control (start, cancel, resume, terminate) in the OpenCode adapter, reporting session events and final state.

## 2. Publication and tree validation

- [x] 2.1 Implement worker-side branch publication; verify the agent has no stable-branch credentials.
- [x] 2.2 Implement clean-tree validation before publish; stop and report a dirty tree or out-of-scope change.

## 3. Pre-commit checks and fix loop

- [x] 3.1 Define the lightweight, separate `validation.preCommit` (`before_scripts`) declaration in `project.yaml` and `contracts/project/schema.json`, distinct from the full `validation` map.
- [x] 3.2 Run the declared pre-commit checks in-sandbox before publishing; return the error to the agent on failure and re-run after a fix commit.
- [x] 3.3 Implement the fix-attempt limit; stop with the last error when reached, and record a permanent (non-retryable) result so the scheduler does not re-dispatch the same task as a new attempt.

## 4. Verification and handoff

- [x] 4.1 Add tests for cancellation, resume, dirty tree, checks-pass, checks-fail-then-fix, missing checks, and limit-reached.
- [x] 4.2 Run `task validate:fast`, `task validate:postgres` and the session fixtures; update `changelog.md` with actual results and material limitations.
- [x] 4.3 Update `docs/product/roadmap.yaml` (M2 references) and submit for human Git review.

## Workflow follow-up

- Obtain human Git review of the session/publish loop, the pre-commit check declaration and the fix-attempt limit before implementation.
- After implementation, independent validation and human review, sync accepted behavior and archive this change with its changelog.
