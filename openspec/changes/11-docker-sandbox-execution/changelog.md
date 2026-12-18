# Changelog

## 2026-12-18 — Implementation

Re-declared the per-attempt confinement requirements against the Docker Sandboxes
(`sbx`) backend and added the in-repo sandbox profile with `project.yaml` as the
single authority.

### Schema and single authority (tasks 1.1–1.3)

- Added `execution.sandbox` (backend, image, writableAllowlist, egressAllowlist,
  resourceLimits) to `contracts/project/schema.json` and `project.yaml`, with a
  `resourceLimits` `$defs`.
- Removed `runtime.isolationProfile` from `contracts/agent-policy/schema.json` and
  the agent-policy parser (`internal/domain/agentpolicy/policy.go`); the parser now
  rejects a stray isolation-profile declaration as an unknown field. Updated
  `.agent-platform/agents.yml` and the compose fixture accordingly.
- Removed the `project_agent_policies.isolation_profile` column via migration
  `000011_drop_isolation_profile.up.sql`; updated `claims.go` and `project_policy.go`
  to stop reading/writing it.
- Documented the "repository declares, platform enforces" boundary and the sandbox
  profile example in `docs/product/project-contract.md`.

### Backend integration (tasks 2.1–2.5)

- Added `internal/worker/isolation`: a swappable `Runtime` interface
  (`Launch`/`Stop`/`Exec`), a `Docker` backend (Docker Sandboxes via `sbx`, fail-closed,
  host-daemon forwarding via `SBX_DAEMON`), a deterministic `Fake` backend, and
  declarative enforcement (`EnforceWrite`/`EnforceRead`/`EnforceEgress`) for the
  writable allowlist, read-only roots, symlink escape and default-deny egress.
- Wired profile resolution into the worker: `cmd/agent-worker/sandbox.go` resolves
  `execution.sandbox` from the checked-out `project.yaml` at the attempt revision and
  fails closed on a missing manifest or unknown backend; `executeClaim` records the
  resolved backend, image and resource limits in the attempt evidence.
- Added host-daemon egress to the `sbx/opencode-deepseek` dev-sandbox mixin and
  documented the sibling-microVM `sbx run` invocation in `sbx/README.md`.

### Interface verification and tests (tasks 3.1, 3.2, 4.1, 4.2)

- Recorded dated `sbx` interface evidence in `docs/knowledge/sbx-interface.md`
  (version v0.54.0, host daemon socket, default-deny egress, filesystem allowlist,
  read-only `:ro` mounting, cleanup verbs).
- Added `tests/fixtures/isolation/sbx-interface.sh`, gated behind a host-daemon
  reachability check that reports a skipped prerequisite when the daemon is
  unreachable (wired into `validate:integration`). Ran it against the live host
  daemon: passed.
- Added adapter-contract and negative tests against the fake backend for write
  outside the workspace, symlink escape, reading another workspace, unapproved
  egress, leftover-sandbox cleanup, unknown-backend refusal, backend-unavailable
  refusal, unreachable-host-daemon refusal and profile parity.

### Verification and handoff (tasks 5.1–5.3)

- `task validate:fast` passed (project, specs, contracts, architecture, protected
  paths, unit tests, unit coverage 19.55% vs 18.4% baseline, vet).
- `task validate:postgres` passed (migrations, API startup, Postgres integration
  tests, coverage 68.34% vs 68.33% updated baseline).
- `task validate:specs` (`openspec validate --changes`) passed for all changes.
- Added a `sandboxDaemon` option to the `nix/modules/agent-worker.nix` module for
  hosts that can host sandboxes.

### Material limitations

- The Docker Sandboxes **launch path** is implemented behind the `isolation.Runtime`
  interface but is **not yet called end-to-end from `executeClaim`**: the worker
  currently resolves and records the profile and fails closed on an unknown backend,
  while the actual microVM launch/exec is gated on interface verification. The
  real-backend fixture is the only `sbx` path exercised in this environment.
- `REQ-ISO-*` were already present in the M2 roadmap (`requirementIds`,
  `targetCapabilities`, `changeRefs`), so task 5.3's "re-add" was a no-op.
- Open research remains: exact `sbx` image format and read-only pinning of the
  pinned agent executable, egress-allowlist expression (hostname-scoped today), the
  precise host-daemon socket forwarding mechanism, and per-workload resource
  overrides (see `docs/knowledge/sbx-interface.md`).

### Pending

- Human Git review of the sandbox profile schema, the single-authority decision and
  the Docker Sandboxes trust boundary (security change; agents cannot self-approve).
- End-to-end launch verification on a host that can host sandboxes (M2 deployment).
