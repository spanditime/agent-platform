# Tasks

## 1. Sandbox profile schema and contract

- [ ] 1.1 Define the in-repo sandbox profile schema in `contracts/project/schema.json` and `project.yaml` (`execution.sandbox`: backend, image, writableAllowlist, egressAllowlist, resourceLimits). Add `check-jsonschema` fixtures.
- [ ] 1.2 Update `docs/product/project-contract.md` with the sandbox profile example and the "repository declares, platform enforces" boundary.

## 2. Backend integration

- [ ] 2.1 Implement the Docker Sandboxes launch path in the worker: resolve the profile at the attempt revision, start the microVM with the writable allowlist, read-only runtime and default-deny egress.
- [ ] 2.2 Implement sandbox lifecycle: terminate the whole sandbox on cancellation/timeout/completion; escalate within a bounded interval; reconcile leftover sandboxes.
- [ ] 2.3 Fail closed when the backend, profile or image is unavailable; record backend, profile revision and negative-check results in attempt evidence.

## 3. Interface verification

- [ ] 3.1 Record dated `sbx` interface evidence in `docs/knowledge/`: version, image format, resource/network controls, and a fixture showing allowlist, default-deny egress and cleanup.

## 4. Negative tests

- [ ] 4.1 Add tests for path escape, symlink escape, reading another workspace, writing outside the workspace, connecting to an unapproved destination, and leaving a sandbox behind.
- [ ] 4.2 Add tests for unknown backend refusal, backend-unavailable refusal, and operator-local/control-plane profile parity.

## 5. Verification and handoff

- [ ] 5.1 Run `task validate:fast`, `task validate:postgres` and the isolation fixtures; update `changelog.md` with actual results and material limitations.
- [ ] 5.2 Update `docs/product/roadmap.yaml` (re-add `REQ-ISO-*` to M2) and submit for human Git review.

## Workflow follow-up

- Obtain human Git review of the sandbox profile schema and the Docker Sandboxes trust boundary before implementation.
- After implementation, independent validation and human review, sync accepted behavior and archive this change with its changelog.
