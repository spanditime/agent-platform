# Proposal

## Why

`03-confined-agent-execution` was archived when the execution backend moved from native/systemd (bubblewrap vs systemd, unresolved) to Docker Sandboxes (`sbx` / `docker sandbox`), Docker's microVM runtime for AI coding agents. The confinement semantics it proposed — per-attempt writable allowlist, read-only runtime, default-deny egress, process containment, fail-closed policy — still apply, but must be re-declared against the Docker Sandboxes backend. The code factory also needs an in-repo sandbox profile so one definition drives both operator-local and control-plane runs.

## What Changes

- Re-declare the per-attempt confinement requirements (`REQ-ISO-001`…`REQ-ISO-007`) with Docker Sandboxes as the backend.
- Add an in-repo sandbox profile with **a single authority in `project.yaml`** (`execution.sandbox`: backend, image, writable allowlist, network egress allowlist, resource limits). The `.agent-platform/agents.yml` `runtime.isolationProfile` field is retired so there is no second source of truth; the worker resolves and enforces the manifest profile for both operator-local and control-plane attempts.
- Treat the sandbox profile as the declarative strict-behavior contract: filesystem, network, process and resource policies are repository-owned and enforced fail-closed.
- Verify the `sbx` runtime interface (version, image format, resource and network controls) with dated evidence before implementation relies on it. Because the development sandbox itself already runs inside an `sbx` microVM, real sandbox launches run as **sibling** microVMs on the host, not nested: the worker, when running inside a dev sandbox, is configured to forward the host `sbx` daemon socket into the sandbox (or the `sbx` CLI is pointed at the host daemon), so `sbx` invocations create sibling microVMs at the host level.
- Fail closed: refuse the attempt when the sandbox cannot be established or no host `sbx` daemon is reachable; no fallback to an unconfined launch, and no rootful Docker socket exposed to agents.

## Capabilities

### New Capabilities

- `execution-isolation`: per-attempt filesystem, network and process confinement for the agent runtime via Docker Sandboxes, with an in-repo sandbox profile and fail-closed policy.

### Modified Capabilities

None. Existing claim, lease and integration behavior remain unchanged.

## Impact

Affected areas: the worker execution profile, the OpenCode adapter launch path, `project.yaml` (sandbox profile), the isolation documentation, and the roadmap (M2 re-adds `REQ-ISO-*`). It requires human review because it changes the security boundary around untrusted project commands. Source targets: `docs/architecture/isolation-and-environments.md`, `docs/architecture/execution-and-integration.md`, `docs/product/roadmap.yaml` M2, `docs/governance/policy.yaml` GOV-013.
