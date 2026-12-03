# Open decisions and assumptions

Status: unresolved. Each decision needs evidence and an ADR before implementation depends on it.

- Exact worker capability contract for entering a managed repository flake and resolving OpenCode.
- Worker process-tree cancellation escalation and restart cleanup beyond the verified OpenCode SIGTERM probe.
- Forgejo review and branch protection semantics, including whether a restricted merge gate is needed.
- Trusted Actions Runner isolation and validation definition protection.
- Native sandbox requirements for untrusted repositories.
- Versioned n8n event authentication and payload shape.
- PostgreSQL migration and schema version conventions.
- Final managed-project manifest schema, including the provisional `project.yaml` development environment, role, skill and governance fields.

Source: [M0/M1 design](../../openspec/changes/bootstrap-control-plane/design.md) and [repository decisions index](README.md).
