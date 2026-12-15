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
- Whether the profile schema is a flat `execution.sandbox` block or a separate `.agent-platform/sandbox.yml` file.
- How egress allowlist entries are expressed (CIDR, host, label) and validated.
