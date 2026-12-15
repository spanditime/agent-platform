# Decisions and research

The baseline selects a modular Go application, PostgreSQL, Forgejo, OpenCode, n8n, OpenSpec, Git, Nix and Taskfile. Version-specific interfaces are unverified. Record each verified external capability with version, evidence, fixture or command, and date before implementation relies on it.

## Open decisions for M2–M4

1. First-boot administrator trust and session model: loopback setup versus a one-time bootstrap secret, cookie/CSRF/TLS details, password policy and recovery.
2. Project agent policy schema: `.agent-platform/agents.yml` fields, relation to `.agents/roles`, and how repository hooks are trusted.
3. Model capability vocabulary and protected-path enforcement: fixed names, allowed write scopes and where the control plane rejects a mismatched claim.
4. Bot credential boundary: one bot per project, Forgejo scopes, grant TTLs and human-comment distinction.
5. Secret broker backend and grant format: local encrypted storage versus SOPS/Vault, agent isolation and redaction.
6. Confined execution backend: bubblewrap versus systemd sandboxing, writable paths and network egress.
7. Comment trigger grammar: authorized actors, deduplication, `/explain`/`/review` behavior and loop prevention.
8. Planning/review output and context budgets, and how proposed requirement changes become separate reviewed changes.
9. Change-delivery readiness: the plan-approval marker, task/dependency parsing, per-project concurrency and merge-continuation identity.
10. Dogfooding scope: the first real platform-delivered change and the human review boundary.

Resolved M0/M1 decisions remain in the archived change records. Record an ADR for each consequential choice, with context, decision, consequences and evidence. [ADR 0001](0001-project-supplied-agent-runtime.md) records runtime ownership; the [archived M0/M1 design](../../openspec/changes/archive/2026-12-03-bootstrap-control-plane/design.md) records the earlier proposal.
