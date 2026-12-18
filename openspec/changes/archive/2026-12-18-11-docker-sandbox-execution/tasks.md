# Tasks

## 1. Sandbox profile schema and contract

- [x] 1.1 Define the in-repo sandbox profile schema in `contracts/project/schema.json` and `project.yaml` (`execution.sandbox`: backend, image, writableAllowlist, egressAllowlist, resourceLimits). Add `check-jsonschema` fixtures.
- [x] 1.2 Make `project.yaml` the single authority: remove `runtime.isolationProfile` from `contracts/agent-policy/schema.json` and the agent-policy parser, and reject any other profile declaration. Update `.agent-platform/agents.yml` accordingly (protected path, human-reviewed).
- [x] 1.3 Update `docs/product/project-contract.md` with the sandbox profile example and the "repository declares, platform enforces" single-authority boundary.

## 2. Backend integration

- [x] 2.1 Introduce an `isolation.Runtime` interface (`Launch`/`Stop`/`Exec`) so the sandbox backend is swappable and unit-testable without a real `sbx`.
- [x] 2.2 Implement the Docker Sandboxes launch path in the worker: resolve the profile at the attempt revision, start the microVM with the writable allowlist, read-only runtime and default-deny egress.
- [x] 2.3 Implement sandbox lifecycle: terminate the whole sandbox on cancellation/timeout/completion; escalate within a bounded interval; reconcile leftover sandboxes.
- [x] 2.4 Fail closed when the backend, profile or image is unavailable or no host `sbx` daemon is reachable; forward the host daemon socket when running inside a dev sandbox so launches create sibling microVMs; record backend, profile revision and negative-check results in attempt evidence.
- [x] 2.5 Add the host `sbx` daemon forwarding to the in-repo dev-sandbox kit (`sbx/opencode-deepseek`) — a capability/allow rule for the host daemon endpoint and a documented `sbx run` invocation — so later agents can launch sibling microVMs from inside this repository's dev sandbox.

## 3. Interface verification

- [x] 3.1 Record dated `sbx` interface evidence in `docs/knowledge/`: version, image format, resource/network controls, and a fixture showing allowlist, default-deny egress and cleanup — produced against the forwarded host daemon.
- [x] 3.2 Gate the real `sbx` fixture behind a host-daemon reachability check and report it as a skipped prerequisite when unreachable; never report it as passing without running it.

## 4. Negative tests

- [x] 4.1 Add adapter-contract tests against the fake backend for path escape, symlink escape, reading another workspace, writing outside the workspace, connecting to an unapproved destination, and leaving a sandbox behind.
- [x] 4.2 Add tests for unknown backend refusal, backend-unavailable refusal, unreachable-host-daemon refusal, and operator-local/control-plane profile parity.

## 5. Verification and handoff

- [x] 5.1 Run `task validate:fast`, `task validate:postgres` and the runnable isolation fixtures; record skipped real-`sbx` checks explicitly; update `changelog.md` with actual results and material limitations.
- [x] 5.2 Add the real-backend verification to the minimal NixOS deployment run (host that can host sandboxes) and document how to forward the host `sbx` daemon socket for in-sandbox testing.
- [x] 5.3 Update `docs/product/roadmap.yaml` (re-add `REQ-ISO-*` to M2) and submit for human Git review.

## Workflow follow-up

- Obtain human Git review of the sandbox profile schema, the single-authority decision and the Docker Sandboxes trust boundary before implementation.
- After implementation, independent validation and human review, sync accepted behavior and archive this change with its changelog.
