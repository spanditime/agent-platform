# role-model-policy Specification

## Purpose

Make role definitions and model capabilities enforceable so a task runs only on a model that can do the role's work, and a coding model reports a requirement problem instead of silently rewriting accepted specs, roadmap or policy.

## Requirements

### Requirement: REQ-ROL-001 Machine-checkable role declarations
Each agent role YAML file SHALL declare machine-checkable required model capabilities and allowed write scopes. The control plane SHALL parse and validate role files and the project agent policy when a project is registered or a change is imported, and SHALL reject a role or policy with an unknown capability, invalid path scope or missing required field. [Source: `docs/product/governance.md`, role configuration; `docs/product/project-contract.md`, task and role metadata; newly proposed.]

#### Scenario: Valid role
- **WHEN** a project registers a role with known capabilities and explicit write scopes
- **THEN** the control plane stores the parsed role requirements and can use them for claim validation

#### Scenario: Unknown capability
- **WHEN** a role or project agent policy declares a capability that the platform does not understand
- **THEN** registration or import fails with an actionable issue and no claim can use that role

#### Scenario: Missing write scope
- **WHEN** a coding role omits its allowed write scopes
- **THEN** the role is rejected rather than treated as unrestricted

#### Scenario: Invalid project policy
- **WHEN** `.agent-platform/agents.yml` is malformed, references an unknown role or selects an unsupported isolation profile
- **THEN** project registration fails without scheduling work

### Requirement: REQ-ROL-002 Model capability records
The control plane SHALL store declared capabilities for each catalog model and SHALL expose them through the administrator catalog API and setup console. A model with unknown or missing capabilities SHALL NOT be considered compatible with a role that requires them. [Source: `docs/product/governance.md`, capable configurable models; accepted `model-catalog` requirements; newly proposed.]

#### Scenario: Register a capable coding model
- **WHEN** an administrator registers a model with the capabilities required for coding
- **THEN** the model can be mapped to a coding workload

#### Scenario: Register a model without capabilities
- **WHEN** an administrator registers a model without declaring capabilities
- **THEN** the catalog records it as capability-unknown and it cannot satisfy a role that requires a capability

### Requirement: REQ-ROL-003 Claim-time role and capability match
The control plane SHALL resolve the task's role, the project mapping and the model capabilities during claim. It SHALL issue a runnable claim only when the mapped model satisfies every required capability for the role. If not, it SHALL issue no claim and SHALL record a task issue naming the role, model and missing capability rather than substituting another model. [Source: user request for model-role enforcement; accepted `model-catalog` claim-time resolution; newly proposed.]

#### Scenario: Compatible model
- **WHEN** a development task maps to an enabled model whose capabilities include the developer role's requirements
- **THEN** the control plane issues a claim and pins the role, model and capability revision

#### Scenario: Incompatible model
- **WHEN** a coding role maps to a model that lacks a required coding capability
- **THEN** no runnable claim is issued and a task issue records the mismatch

#### Scenario: Mapping changes during an attempt
- **WHEN** an administrator changes the mapping after a claim
- **THEN** the pinned attempt uses its recorded role and capability revision and is not silently re-evaluated

### Requirement: REQ-ROL-004 Protected requirement paths
Accepted specs, the roadmap, governance policy, role definitions, the project manifest and `.agent-platform/agents.yml` SHALL be protected paths. An attempt that modifies one SHALL stop before integration, preserve the diff as evidence and record an issue. [Source: user request that coding models stop and report instead of silently rewriting specs; `docs/product/project-contract.md`; `docs/governance/policy.yaml` GOV-007/GOV-009/GOV-012; newly proposed.]

#### Scenario: Coding attempt edits an accepted spec
- **WHEN** the worker detects that the attempt changed a file under the accepted specs directory
- **THEN** the attempt is not published for integration and a spec issue records the change and rationale

#### Scenario: Coding attempt edits the roadmap or policy
- **WHEN** the attempt changes the roadmap, governance policy or role definitions
- **THEN** the same protected-path stop applies and the issue identifies the affected file

#### Scenario: Approved requirement change
- **WHEN** a human-approved change explicitly authorizes a protected-path update
- **THEN** the attempt may modify only the paths and revisions named by that approval

#### Scenario: Code and tests
- **WHEN** the attempt changes only its allowed code, test and change-artifact paths
- **THEN** the protected-path guard does not block the attempt

### Requirement: REQ-ROL-006 Project agent policy
The project SHALL own `.agent-platform/agents.yml` describing model capabilities, role requirements, allowed tools, write scopes, protected paths and the approved OpenCode runtime/isolation profile. The control plane SHALL treat it as authoritative and SHALL NOT let the agent modify it to expand its permissions. [Source: user request for per-project OpenCode configuration; `docs/product/project-contract.md`; newly proposed.]

#### Scenario: Policy selects the runtime profile
- **WHEN** a project policy selects an approved OpenCode version and isolation profile
- **THEN** the claim pins those selections and the worker refuses an unsupported choice

#### Scenario: Agent edits its policy
- **WHEN** an attempt changes `.agent-platform/agents.yml`
- **THEN** the attempt stops, the change is not published, and a spec issue records the attempted policy change

#### Scenario: Repository hook or CI guard
- **WHEN** the repository provides a pre-commit hook or CI check for protected paths
- **THEN** it rejects the same protected-path changes independently of the worker guard

#### Scenario: Policy missing
- **WHEN** a project has no agent policy and one is required by its execution profile
- **THEN** the project cannot schedule a claim until a valid policy is approved

### Requirement: REQ-ROL-005 Task and spec issue lifecycle
The control plane SHALL persist task and spec issues with stable IDs, severity, affected task or capability, evidence reference, creation time and resolution state. It SHALL expose them through the API and setup console and SHALL keep an issue open until a human or an authorized follow-up change resolves it. [Source: `docs/product/governance.md`, findings and remediation; newly proposed.]

#### Scenario: Capability mismatch issue
- **WHEN** a claim is blocked by a missing model capability
- **THEN** an open issue is visible for the task with the missing capability and no claim ID

#### Scenario: Protected-path issue
- **WHEN** an attempt is stopped for modifying a protected path
- **THEN** an open spec issue references the attempt evidence and remains visible after restart

#### Scenario: Resolve issue
- **WHEN** an authorized human or approved change resolves the issue
- **THEN** the issue records the resolver, resolution and resulting revision

### Requirement: REQ-ROL-007 Declarative agent setup
The project agent policy SHALL declare, for each role, the tool set the agent may use, the secret references it may access, and the policies that apply — the repository work policy and the sandbox policy. The worker SHALL configure the agent with only the declared tools and secret references and SHALL deny anything not declared. [Source: `docs/product/governance.md`; `docs/architecture/isolation-and-environments.md`; newly proposed.]

#### Scenario: Declared tools only
- **WHEN** an agent attempts to use a tool not declared for its role
- **THEN** the tool is unavailable and the attempt records the denial

#### Scenario: Declared secret references
- **WHEN** a role declares a secret reference (e.g. an MCP token) by name
- **THEN** the platform resolves a short-lived grant for the approved attempt and never exposes a durable value

#### Scenario: Policies applied
- **WHEN** the worker prepares an attempt
- **THEN** it applies the repository work policy and the sandbox policy declared for the role

#### Scenario: Undeclared secret
- **WHEN** an agent requests a secret not declared for its role
- **THEN** the request is denied and recorded
