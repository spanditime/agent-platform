# Design

## Context

`03-confined-agent-execution` was archived when the execution backend moved to Docker Sandboxes (`sbx` / `docker sandbox`). This iteration re-declares the confinement requirements against that backend and adds the in-repo sandbox profile so one definition drives both operator-local and control-plane attempts.

## Sandbox profile

The repository declares the sandbox profile in `project.yaml` under `execution.sandbox`:

```yaml
execution:
  profile: docker-sandbox
  supportedProfiles: [docker-sandbox]
  sandbox:
    backend: docker-sandboxes
    image: <project-supplied or platform-default image>
    writableAllowlist: [workspace, agent-home, tmp]
    egressAllowlist: [control-plane inference, Git broker, approved providers]
    resourceLimits: {cpu, memory, timeout}
```

The exact schema is finalized and validated in this iteration against `contracts/project/schema.json`. The worker resolves the profile at the attempt's project revision and enforces it; it refuses an attempt whose profile names an unsupported backend.

## Profile authority (single source)

`project.yaml` is the sole authority for the sandbox profile. The `.agent-platform/agents.yml` `runtime.isolationProfile` field (currently `disposable-fixture`, schema `contracts/agent-policy/schema.json`) is removed, and the agent-policy schema/parser no longer accept it. Registration and claim-time validation instead read the manifest `execution.sandbox` block. This removes the current contradiction where the manifest names `docker-sandbox` but the agent policy still names `disposable-fixture`. Any change that re-introduces a runtime profile elsewhere is rejected as a validation error.

## Sibling microVMs and testing strategy

The development sandbox (this workspace) already runs inside a Docker Sandbox microVM. Docker Sandboxes do not nest, so a real `sbx` launch from inside it must create a **sibling** microVM on the host rather than a nested one. The worker supports two modes:

- **Host-daemon forwarding:** the dev sandbox mounts/forwards the host `sbx` daemon socket (or the `sbx` CLI is configured to talk to the host daemon), so `sbx` invocations from inside create sibling microVMs at the host level.
- **Fail-closed when unreachable:** if no host `sbx` daemon is reachable, the worker refuses the attempt with an explicit isolation-capability failure instead of degrading to process-level isolation.

Verification surfaces:

- **Adapter contract (always runs here):** an `isolation.Runtime` interface with `Launch`/`Stop`/`Exec` is tested against a deterministic fake/command shim for allowlist, default-deny egress, fail-closed backend-unavailable, cancellation escalation and cleanup reconciliation. This mirrors the existing OpenCode adapter fake-`nix` unit tests.
- **Real backend fixture (gated):** a fixture that actually starts `sbx` through the forwarded host daemon is gated behind a reachability check; when the host daemon is unavailable it is reported as a skipped prerequisite, never as passing. Dated `sbx` interface evidence (version, image format, resource/network controls, cleanup) is recorded against the host daemon.
- **Deployment-level verification:** the minimal NixOS deployment (verified in `07-dogfood-first-change`) runs the real backend on a host that can host sandboxes; that is where end-to-end confinement evidence is produced for later agents developing this repository.

## Backend and trust boundary

- The agent runs inside a Docker Sandboxes microVM; the writable allowlist, read-only runtime and default-deny egress are the VM's mount and network policy.
- The control plane brokers inference and Git through attempt-scoped grants on approved endpoints; the sandbox holds no long-lived provider credential.
- No rootful Docker socket is exposed to the agent.
- Cancellation terminates the whole sandbox; leftover sandboxes are reconciled and reported.

## Interface verification

The `sbx` runtime interface (version, image format, resource and network controls, cleanup) is unverified. Before implementation relies on it, record dated evidence in `docs/knowledge/`: a fixture run showing the allowlist, default-deny egress and sandbox cleanup, plus the `sbx` version. A failure to establish the boundary is a capability failure, not a silent fallback.

## Recovery

- A failed sandbox setup leaves the task unclaimed or the attempt failed, never unconfined.
- Sandbox cleanup is idempotent; reconciliation removes leftover sandboxes after a worker restart.
- The attempt result records the backend, profile revision and negative-check outcomes.

## Open research

- Exact `sbx` image format and how the project flake's pinned agent executable is made available read-only inside the image.
- How egress allowlist entries are expressed (CIDR, host, label) and validated.
- How the host `sbx` daemon socket is forwarded into the dev sandbox (socket mount vs CLI endpoint configuration) so in-sandbox calls create sibling microVMs.
- Whether `execution.sandbox` resource limits need per-workload overrides (the per-role model-routing capability is deferred to M3).
