# Spec Delta

## Purpose

Confine each OpenCode attempt to the paths, processes and network destinations it is allowed to use, and refuse execution rather than run unconfined when the boundary cannot be established.

## ADDED Requirements

### Requirement: REQ-ISO-001 Per-attempt filesystem allowlist
The worker SHALL run the agent with an explicit writable allowlist containing only the attempt workspace, its private agent home and its private temporary directory. All other host paths SHALL be inaccessible or read-only. [Source: `docs/architecture/isolation-and-environments.md`; `docs/governance/policy.yaml` GOV-013; newly proposed.]

#### Scenario: Write inside the workspace
- **WHEN** the agent creates or modifies a file inside the attempt workspace
- **THEN** the write succeeds and the file is visible to the attempt

#### Scenario: Write outside the workspace
- **WHEN** the agent attempts to write to the operator home, control-plane state, another attempt or an absolute host path outside the allowlist
- **THEN** the write is denied and the attempt records an isolation violation

#### Scenario: Read another workspace
- **WHEN** the agent attempts to read another attempt's workspace or a control-plane secret file
- **THEN** access is denied and the attempt records an isolation violation

#### Scenario: Symlink escape
- **WHEN** the agent creates a symlink inside the workspace that points outside the allowlist and follows it
- **THEN** the target remains inaccessible

### Requirement: REQ-ISO-002 Read-only runtime and toolchain
The worker SHALL expose the Nix store, project flake inputs and required system runtime paths as read-only. The agent SHALL NOT modify the pinned toolchain, the project flake lock or the platform packages during an attempt. [Source: `docs/architecture/execution-and-integration.md`; newly proposed.]

#### Scenario: Modify the Nix store
- **WHEN** the agent attempts to write to the Nix store or the project flake lock
- **THEN** the write is denied and the pinned environment remains unchanged

#### Scenario: Resolve the pinned runtime
- **WHEN** the confined attempt starts the project devShell
- **THEN** it resolves the same pinned OpenCode executable and version as the unconfined capability probe

### Requirement: REQ-ISO-003 Network allowlist
The worker SHALL deny arbitrary network egress from the agent runtime by default and SHALL allow only destinations required for the attempt: the loopback control-plane inference and Git broker endpoints and explicitly approved provider endpoints. It SHALL NOT expose the control-plane database, host services or another attempt's broker credentials. [Source: `docs/architecture/isolation-and-environments.md`, default-deny egress; newly proposed.]

#### Scenario: Approved inference endpoint
- **WHEN** the agent calls the attempt-scoped inference proxy on the loopback control plane
- **THEN** the request is allowed

#### Scenario: Unapproved destination
- **WHEN** the agent attempts to connect to an unapproved external host or a host-local service outside the allowlist
- **THEN** the connection is denied and the attempt records an isolation violation

#### Scenario: Direct provider credential use
- **WHEN** the agent attempts to reach a provider endpoint without the control-plane inference grant
- **THEN** the request is denied and no long-lived provider credential is available to the agent

### Requirement: REQ-ISO-004 Process containment and cleanup
The worker SHALL run the agent in its own process group or equivalent boundary and SHALL terminate the entire tree on cancellation, timeout or completion. It SHALL escalate from graceful termination to forced termination within a bounded interval and SHALL report leftover processes. [Source: `docs/architecture/scheduling-and-workers.md`; `docs/architecture/isolation-and-environments.md`; newly proposed.]

#### Scenario: Cancellation during inference
- **WHEN** an attempt is cancelled while OpenCode is waiting for a model response
- **THEN** the worker terminates the process tree within the bound and reports a cancelled result

#### Scenario: Child process survives
- **WHEN** the agent starts a child process that ignores graceful termination
- **THEN** the worker escalates, cleans it up and reports the cleanup outcome

### Requirement: REQ-ISO-005 Fail-closed isolation and evidence
The worker SHALL verify the required confinement policy before invoking the agent. If the backend, policy or required mount is unavailable, the worker SHALL refuse the attempt with an explicit capability failure and SHALL NOT fall back to an unconfined launch. It SHALL record the backend, policy revision and negative-check results in the attempt evidence. [Source: `docs/architecture/isolation-and-environments.md`, refuse execution when isolation is insufficient; newly proposed.]

#### Scenario: Backend unavailable
- **WHEN** the configured confinement backend is missing or cannot initialize
- **THEN** the attempt fails before OpenCode starts and reports an explicit isolation-capability error

#### Scenario: Verification failure
- **WHEN** a preflight confinement check fails
- **THEN** the worker does not run the agent and records the failed check

#### Scenario: Evidence record
- **WHEN** a confined attempt completes
- **THEN** its result identifies the isolation backend, policy revision and observed negative-check outcomes without exposing secrets
