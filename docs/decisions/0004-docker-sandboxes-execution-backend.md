# ADR 0004: Docker Sandboxes as the execution backend

Status: proposed for human Git review (2026-12-15). Replaces the earlier open decision (bubblewrap vs systemd) in `docs/decisions/open-decisions.md`.

## Context

The initial target was native/systemd execution with containers/VMs as optional backends, and open decision #6/#11 left bubblewrap vs systemd unresolved. The code factory needs one sandbox definition that behaves identically when an operator runs an agent locally (audits, hotfixes) and when the control plane launches it in the background. A native/systemd boundary does not port cleanly across operator machines, and a per-host bubblewrap policy would diverge from the platform's enforcement.

## Decision

Use Docker Sandboxes — Docker's microVM runtime for AI coding agents, managed via the `sbx` CLI or `docker sandbox` command — as the execution backend for agent runs. The repository's `project.yaml` declares the sandbox profile (`execution.profile: docker-sandbox`); the full per-attempt shape (image, writable allowlist, network egress allowlist, resource limits) is defined in a follow-on iteration. The platform resolves and enforces the profile, and the operator's machine runs the same profile.

The per-attempt writable allowlist, read-only runtime, default-deny egress, process containment and fail-closed policy from the superseded `03-confined-agent-execution` carry over unchanged. No rootful Docker socket is exposed to agents.

## Consequences

- Stronger, portable isolation than native/systemd; one profile drives both operator-local and control-plane runs.
- The `sbx` runtime interface (version, image format, resource and network controls) must be verified with dated evidence before implementation relies on it; it is recorded as a verified fact, not assumed.
- Supersedes `03-confined-agent-execution` (archived 2026-12-15) and closes the bubblewrap-vs-systemd open decision.

## Review coverage

- **Isolation:** per-attempt allowlist, read-only runtime, default-deny egress and fail-closed semantics are preserved from `REQ-ISO-001`…`REQ-ISO-005`, re-declared under the Docker Sandboxes backend in the follow-on iteration.
- **Portability:** the same in-repo profile is the contract for both modes; the platform does not add a divergent second boundary.
- **Evidence:** the `sbx` interface verification task is recorded in `openspec/changes/archive/2026-12-16-10-code-factory-operating-model`.
