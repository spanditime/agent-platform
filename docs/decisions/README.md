# Decisions and research

The baseline selects a modular Go application, PostgreSQL, Forgejo, OpenCode, n8n, OpenSpec, Git, Nix and Taskfile. Version-specific interfaces are unverified. Record each verified external capability with version, evidence, fixture or command, and date before implementation relies on it.

## Open decisions for M0

1. Worker runtime capability and managed-project flake contract supplying a pinned OpenCode executable; headless command, event format, cancellation and authentication verified inside that devShell.
2. Forgejo draft PR, review, checks, branch protection and merge-gate guarantees.
3. Actions Runner isolation and trusted validation configuration.
4. OpenSpec CLI was initialized at version 2.3.0; see [research evidence](../knowledge/external-integration-research.md). Future version changes still need review.
5. n8n webhook event authentication and normalized payload contract.
6. Native isolation requirements and fallback when boundaries are insufficient.

Record an ADR for a consequential choice, with context, decision, consequences and evidence. [ADR 0001](0001-project-supplied-agent-runtime.md) records runtime ownership. Other proposed choices are in the [M0/M1 design](../../openspec/changes/bootstrap-control-plane/design.md).
