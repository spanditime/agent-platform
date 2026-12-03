# Design

## Context

Role files currently contain purpose, responsibilities, inputs, outputs, permitted/prohibited operations and approval boundaries. `project.yaml` points at `.agents/roles` and declares validation commands. The control plane ignores both for claim decisions. Model records contain provider, runtime slug and enabled state but no capabilities. The worker reports changed files, so it can detect a protected-path write after the fact even before a pre-edit hook exists. There is no project-owned file for the OpenCode runtime configuration or model capability policy.

## Role schema

Extend the existing declarative role document rather than replacing it:

```yaml
capabilities:
  requiredModel: [coding, tool-use, structured-output]
writeScopes:
  allowed:
    - "cmd/**"
    - "internal/**"
    - "tests/**"
    - "openspec/changes/<approved-change>/**"
  protected:
    - "openspec/specs/**"
    - "docs/product/roadmap.yaml"
    - "docs/governance/policy.yaml"
    - ".agents/roles/**"
    - "project.yaml"
```

`capabilities.requiredModel` names platform-defined model capabilities, not provider-specific feature names. `writeScopes.allowed` is a closed allowlist for a coding attempt. `writeScopes.protected` is denied even if a broader allowlist would match. Paths are repository-relative, normalized and checked for traversal and symlink escape.

## Project agent policy

The repository owns `.agent-platform/agents.yml`, analogous to a CI workflow file:

```yaml
version: 1
runtime:
  kind: opencode
  version: 2.4.1
  isolationProfile: native-confined
agents:
  developer:
    requiredModel: [coding, tool-use, structured-output]
    allowedPaths: ["cmd/**", "internal/**", "tests/**", "openspec/changes/<change>/**"]
    protectedPaths: ["openspec/specs/**", "docs/product/roadmap.yaml", "docs/governance/policy.yaml", ".agents/roles/**", ".agent-platform/agents.yml", "project.yaml"]
  reviewer:
    requiredModel: [review, long-context]
    readOnly: true
```

The control plane parses this file at the registered revision and pins its revision in the claim. The worker mounts it read-only and never edits it. The file is protected by the worker changed-path guard, a repository pre-commit/CI hook where available, and branch protection. A model cannot expand its own permissions by editing this file in the same attempt.

## Model capability records

The catalog model record gains a `capabilities` array and a capability revision. Capabilities are platform-defined vocabulary such as `coding`, `planning`, `review`, `tool-use`, `structured-output`, `vision` and `long-context`. Unknown names are rejected. An empty or absent capability set is capability-unknown, not universal.

## Enforcement points

1. **Project registration/import.** Parse role YAML and `.agent-platform/agents.yml`, validate required fields, capabilities, runtime and isolation selections, and reject a policy that would be unrestricted or malformed.
2. **Mapping update.** Warn or reject when a project maps a role-bearing workload kind to a model that lacks the role's required capabilities. Rejection is preferred at claim time because mappings may be staged before a model is enabled; the console should still show the mismatch early.
3. **Claim resolution.** Resolve task role, mapping revision, model revision and capabilities in the same transaction that pins the attempt. If the model does not satisfy the role, create a task issue and return no claim.
4. **Post-run write guard.** Compare changed paths against allowed/protected scopes before publication. A protected-path change stops the attempt, keeps the diff as evidence and creates a spec issue. It does not publish a PR.
5. **Human resolution.** An issue can be resolved by a human decision or an approved change that explicitly names the protected path and revision. The platform never marks a protected-path change approved merely because CI passed.

## Data ownership and recovery

- The control plane owns role parsing results, capability revisions, issues and claim decisions.
- The managed repository owns the role and manifest files; the platform indexes the approved revision and does not edit them.
- Issues live in PostgreSQL with an evidence reference to the attempt or changed paths. They survive restart and are idempotent by issue key.
- If a role file changes after a claim, the pinned attempt keeps its recorded role revision. A new claim uses the new revision.
- If the worker cannot evaluate the write guard, the attempt fails closed rather than publishing.

## Dogfooding boundary

This repository's `.agents/roles/developer.yaml` would declare coding capabilities and write scopes for code, tests and the approved change directory. `.agent-platform/agents.yml` would select the pinned OpenCode version and confined profile and name the protected paths. It would protect `openspec/specs/`, `docs/product/roadmap.yaml`, governance policy, role files, `.agent-platform/agents.yml` and `project.yaml`. A coding model that discovers a stale requirement must open a spec issue or propose a separate change; it cannot edit the accepted spec inside a code task.

## Open research

- Decide whether capability names are a fixed platform vocabulary or extendable per project. A fixed vocabulary is easier to enforce but less flexible.
- Verify whether the worker can reliably detect symlink-mediated writes and renames on all supported filesystems.
- Decide whether the mapping API should reject an incompatible mapping or only surface it. The recommendation is to allow staging but block the claim.
- Record the protected-path boundary, project policy schema and capability vocabulary in an ADR.
- Decide whether `.agent-platform/agents.yml` is required for every project or only for projects that opt into the confined profile.
- Verify that pre-commit hooks can be installed and trusted in managed repositories without giving the agent a way to disable them.

## Alternatives considered

- Prompt-only instructions: rejected because they cannot prevent a model from editing a file.
- Git branch protection for specs only: useful but does not stop the attempt from producing a misleading implementation branch; the worker guard stops it earlier.
- Per-model prompt tuning: insufficient without a recorded capability contract.
