# Proposal

## Why

Role files currently describe responsibilities and skills, but no platform component parses them, model records have no capabilities, and there is no project-owned place to configure the OpenCode agent runtime. A project can map a coding workload to a model that cannot code. A coding model can also rewrite the file that defines its own permissions. Dogfooding needs a project-level agent policy that is validated, enforced and protected from the agent it governs.

## What Changes

- Introduce `.agent-platform/agents.yml` as the project-owned agent runtime policy. It describes model capabilities, role-to-capability requirements, allowed tools and write scopes, protected paths, and the OpenCode runtime/profile selection for the project.
- Extend role YAML with machine-checkable required capabilities and write scopes. Validate role files and the project agent policy on project registration/import.
- Extend catalog model records with declared capabilities. Refuse a runnable claim when the mapped model lacks a capability required by the task's role; record a task issue instead of substituting another model.
- Treat accepted specs, roadmap, governance policy, role definitions, the project manifest and `.agent-platform/agents.yml` as human-owned protected paths. A coding attempt that modifies a protected path SHALL stop, leave the attempt unpublished, and record a task/spec issue.
- Prevent the agent from changing its own policy through defense in depth: worker changed-path validation, repository hooks or CI checks where available, and no auto-approval. The platform does not rely on a prompt instruction.
- Add a task-issue API and console view for capability mismatches and protected-path violations.
- Allow the project policy to select an approved OpenCode version, provider class and isolation profile without hardcoded model IDs.

This proposal is planning only. Role files and `project.yaml` are declarative and unenforced today; the project agent policy, capability matching, protected-path guard and issue reporting are newly proposed.

## Capabilities

### Modified Capabilities

- `role-model-policy`: role declarations, project agent policy, model capability matching, protected-path write guards and task/spec issue reporting.

## Impact

Affected areas are `.agents/roles/*.yaml`, a new `.agent-platform/agents.yml`, `project.yaml`, model catalog schema/API, claim resolution, worker result validation, task/issue persistence and the admin console. It requires human Git review because it changes what a claim can authorize and which files an agent may change. Source targets: `docs/product/governance.md`, `docs/product/project-contract.md`, `docs/architecture/execution-and-integration.md`, `docs/product/roadmap.yaml` M2, and `docs/governance/policy.yaml` GOV-008/GOV-009/GOV-012.
