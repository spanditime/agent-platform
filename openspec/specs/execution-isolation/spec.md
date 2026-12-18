# execution-isolation Specification

## Purpose

Confine each agent attempt inside a Docker Sandbox (`sbx`) to the paths, processes and network destinations it is allowed to use, and refuse execution rather than run unconfined when the sandbox cannot be established.

## Requirements

### Requirement: REQ-ISO-001 Per-attempt filesystem allowlist
The worker SHALL run the agent inside a Docker Sandbox with an explicit writable allowlist containing only the attempt workspace, its private agent home and its private temporary directory. All other host paths SHALL be inaccessible or read-only. [Source: `docs/architecture/isolation-and-environments.md`; `docs/governance/policy.yaml` GOV-013; newly proposed.]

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
The sandbox SHALL expose its pinned runtime, project toolchain and Nix store inputs as read-only. The agent SHALL NOT modify the pinned toolchain, the project flake lock or the platform packages during an attempt. [Source: `docs/architecture/execution-and-integration.md`; newly proposed.]

#### Scenario: Modify the pinned runtime
- **WHEN** the agent attempts to write to the pinned runtime, the Nix store or the project flake lock
- **THEN** the write is denied and the pinned environment remains unchanged

#### Scenario: Resolve the pinned runtime
- **WHEN** the confined attempt starts
- **THEN** it resolves the same pinned agent executable and version as the unconfined capability probe

### Requirement: REQ-ISO-003 Network allowlist
The sandbox SHALL deny arbitrary network egress from the agent runtime by default and SHALL allow only destinations required for the attempt: the control-plane inference and Git broker endpoints and explicitly approved provider endpoints. It SHALL NOT expose the control-plane database, host services or another attempt's broker credentials. [Source: `docs/architecture/isolation-and-environments.md`, default-deny egress; newly proposed.]

#### Scenario: Approved inference endpoint
- **WHEN** the agent calls the attempt-scoped inference endpoint on the control plane
- **THEN** the request is allowed

#### Scenario: Unapproved destination
- **WHEN** the agent attempts to connect to an unapproved external host or a host-local service outside the allowlist
- **THEN** the connection is denied and the attempt records an isolation violation

#### Scenario: Direct provider credential use
- **WHEN** the agent attempts to reach a provider endpoint without the control-plane inference grant
- **THEN** the request is denied and no long-lived provider credential is available to the agent

### Requirement: REQ-ISO-004 Sandbox lifecycle and cleanup
The worker SHALL terminate the entire sandbox on cancellation, timeout or completion. It SHALL escalate from graceful termination to forced termination within a bounded interval and SHALL report leftover sandboxes. [Source: `docs/architecture/scheduling-and-workers.md`; `docs/architecture/isolation-and-environments.md`; newly proposed.]

#### Scenario: Cancellation during inference
- **WHEN** an attempt is cancelled while the agent is waiting for a model response
- **THEN** the worker terminates the sandbox within the bound and reports a cancelled result

#### Scenario: Sandbox survives
- **WHEN** a sandbox ignores graceful termination
- **THEN** the worker escalates, removes it and reports the cleanup outcome

### Requirement: REQ-ISO-005 Fail-closed isolation and evidence
The worker SHALL verify the sandbox profile and backend before invoking the agent. If the backend, profile or required kit is unavailable, the worker SHALL refuse the attempt with an explicit capability failure and SHALL NOT fall back to an unconfined launch. It SHALL record the backend, profile revision and negative-check results in the attempt evidence. [Source: `docs/architecture/isolation-and-environments.md`, refuse execution when isolation is insufficient; newly proposed.]

#### Scenario: Backend unavailable
- **WHEN** the Docker Sandboxes runtime is missing or cannot initialize
- **THEN** the attempt fails before the agent starts and reports an explicit isolation-capability error

#### Scenario: Verification failure
- **WHEN** a preflight confinement check fails
- **THEN** the worker does not run the agent and records the failed check

#### Scenario: Evidence record
- **WHEN** a confined attempt completes
- **THEN** its result identifies the sandbox backend, profile revision and observed negative-check outcomes without exposing secrets

### Requirement: REQ-ISO-006 In-repo sandbox profile
The repository SHALL declare the sandbox profile — backend, base agent kit, optional mixin kits, writable allowlist, network egress allowlist and resource limits — in `project.yaml`. The worker SHALL resolve and enforce that profile for both operator-local and control-plane attempts, and SHALL refuse an attempt whose profile names an unknown backend or missing/invalid kit. [Source: `docs/product/project-contract.md`; `docs/product/scope.md`; newly proposed.]

#### Scenario: Operator-local and control-plane parity
- **WHEN** the same project revision is run by an operator locally and by the control plane
- **THEN** both attempts resolve the same sandbox profile and enforce the same kit, allowlist, egress and resource limits

#### Scenario: Unknown backend
- **WHEN** a profile names a backend the worker does not support
- **THEN** the worker refuses the attempt with an explicit capability failure

#### Scenario: Missing or invalid kit
- **WHEN** a profile omits the base kit or contains a malformed or duplicate kit reference
- **THEN** the worker refuses the attempt with an explicit sandbox-kit failure and does not fall back to an unconfined launch

### Requirement: REQ-ISO-007 Declarative sandbox policies
The sandbox profile SHALL declare the strict behavior as repository-owned policy — filesystem allowlist, network egress allowlist, process and resource limits, and sandbox policies. The worker SHALL enforce the declared policy strictly and SHALL fail closed and record the deviation when an attempt tries to exceed it. [Source: `docs/product/scope.md`; `docs/product/project-contract.md`; newly proposed.]

#### Scenario: Declared policy enforced
- **WHEN** an attempt stays within the declared allowlist, egress and limits
- **THEN** the sandbox permits the work and records the policy revision

#### Scenario: Deviation fails closed
- **WHEN** an attempt tries to exceed a declared policy (write outside the allowlist, unapproved egress, or exceed a resource limit)
- **THEN** the sandbox denies the action and records the deviation

#### Scenario: Policy revision pinned
- **WHEN** an attempt runs against a project revision
- **THEN** the sandbox enforces the policy revision pinned at claim, not a later change
