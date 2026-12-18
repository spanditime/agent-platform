# Spec Delta

## MODIFIED Requirements

### Requirement: REQ-ISO-002 Read-only runtime and toolchain
The sandbox SHALL expose its pinned runtime, project toolchain and Nix store inputs as read-only. The agent SHALL NOT modify the pinned toolchain, the project flake lock or the platform packages during an attempt. [Source: `docs/architecture/execution-and-integration.md`; newly proposed.]

#### Scenario: Modify the pinned runtime
- **WHEN** the agent attempts to write to the pinned runtime, the Nix store or the project flake lock
- **THEN** the write is denied and the pinned environment remains unchanged

#### Scenario: Resolve the pinned runtime
- **WHEN** the confined attempt starts
- **THEN** it resolves the same pinned agent executable and version as the unconfined capability probe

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
