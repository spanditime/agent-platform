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

### Completion of remaining tasks (tasks 2.2–2.4, 5.2)

- Wired the Docker Sandboxes runtime into the worker claim path:
  `executeClaimWithRuntime` resolves `project.yaml` at the attempt revision,
  resolves symbolic egress labels to concrete destinations, maps writable labels
  to workspace/agent-home/tmp, mounts read-only runtime roots, launches `sbx`,
  runs OpenCode and test steps through sandbox exec, and records backend, image,
  profile revision (SHA-256 of the manifest), preflight negative checks, cleanup
  and reconciliation in attempt evidence.
- Fixed the `sbx` invocation to the verified v0.54 CLI: `create --template
  --cpus --memory` with writable mounts, `:ro` mounts, sandbox-scoped
  `policy allow network` rules, and daemon reachability through `daemon status`.
- Implemented lifecycle cleanup: graceful `sbx stop` bounded by a grace interval
  then forced `sbx rm --force` escalation on completion, cancellation and timeout,
  plus worker-prefix reconciliation of leftover `ap-*` sandboxes before launch.
- Added fail-closed preflight probes against a launched sandbox (write outside
  allowlist, read unmounted host path, write into read-only runtime, default-deny
  policy), typed `ErrUnavailableImage`/`ErrBackendUnavailable` refusal, and
  `SBX_DAEMON` host-daemon forwarding in the NixOS module.
- Extended fixture coverage with a deterministic `fake-sbx.sh` shim and
  `templates/managed-project/project.yaml` so worker fixtures exercise the launch
  path without a host daemon, while `tests/fixtures/isolation/sbx-interface.sh`
  remains the gated real-backend check. Updated worker launch fixtures, the
  agent-worker NixOS module (`sandboxPackage`, `docker-sandbox` default profile),
  isolation/deployment docs and the minimal NixOS deployment run instructions for
  real sandboxes and host daemon forwarding.

### Completion validation (2026-12-18)

- `nix develop path:. --command task validate:fast` — passed (project, specs,
  contracts, architecture, protected paths, unit tests, unit coverage gate 23.77%
  vs 18.4% baseline, vet).
- `nix develop path:. --command task validate:postgres` — passed (startup,
  migrations, all `TestPostgres*`, PostgreSQL coverage 68.34% vs 68.33% baseline).
- `bash scripts/test-worker-fixture.sh`, `scripts/test-deepseek-worker-fixture.sh`,
  `scripts/test-agent-policy-fixture.sh` and
  `tests/fixtures/secrets/external-service.sh` — passed through the
  deterministic `fake-sbx.sh` launch shim.
- `bash tests/fixtures/isolation/sbx-interface.sh` — passed against the live host
  daemon (sbx v0.54.0): default-deny policy present, host-daemon egress enabled,
  sandbox create/remove with no leftover.
- `nix flake check path:.` — module and check derivations evaluated, including the
  updated agent-worker module; package builds failed in the pre-existing Go
  vendoring step (`inconsistent vendoring`, unrelated to this change's
  stdlib-only additions), so packaging binaries were not rebuilt here.

### Material limitations

- The real-backend fixture verifies the `sbx` CLI interface, policies and
  create/remove cycle, and Go adapter-contract tests verify the worker's launch,
  exec, probe, stop-escalation and reconcile command paths with a deterministic
  `sbx` shim. A full worker-owned real-image attempt on a sandbox-capable NixOS
  host is documented as the minimal deployment verification but was not run here
  (no project image template was provisioned on this host).
- Global host policy allows from `local-policy` can broaden egress beyond the
  per-sandbox allowlist; the worker adds sandbox-scoped allow rules and requires
  the global `default-deny-all` fallback but cannot remove pre-existing host-wide
  allows without host policy changes. This is recorded in
  `docs/knowledge/sbx-interface.md`.
- `REQ-ISO-*` were already present in the M2 roadmap (`requirementIds`,
  `targetCapabilities`, `changeRefs`), so task 5.3's "re-add" was a no-op.
- Open research remains: exact `sbx` image format and read-only pinning of the
  pinned agent executable, whether egress entries need CIDR/label forms beyond
  hostnames, the final host daemon socket bridge implementation, and per-workload
  resource overrides (see `docs/knowledge/sbx-interface.md`).

### Pending

- Archived to `openspec/changes/archive/2026-12-18-11-docker-sandbox-execution` on branch `11-docker-sandbox-execution-complete`; main spec synced to `openspec/specs/execution-isolation/spec.md`. Branch awaits human Git review before incorporation.

- Human Git review of the sandbox profile schema, the single-authority decision and
  the Docker Sandboxes trust boundary (security change; agents cannot self-approve).
- End-to-end launch verification on a host that can host sandboxes (M2 deployment).
