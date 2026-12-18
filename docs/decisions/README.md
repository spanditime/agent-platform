# Decisions and research

The baseline selects a modular Go application, PostgreSQL, Forgejo, OpenCode, n8n, OpenSpec, Git, Nix and Taskfile. Version-specific interfaces are unverified. Record each verified external capability with version, evidence, fixture or command, and date before implementation relies on it.

## Open decisions for M2–M4

1. First-boot administrator trust and session model: loopback setup versus a one-time bootstrap secret, cookie/CSRF/TLS details, password policy and recovery.
2. Project agent policy schema: `.agent-platform/agents.yml` fields, relation to `.agents/roles`, and how repository hooks are trusted.
3. Model capability vocabulary and protected-path enforcement: fixed names, allowed write scopes and where the control plane rejects a mismatched claim.
4. Bot credential boundary (resolved by [ADR 0007](0007-project-bot-credential-boundary.md)): one bot per project, Forgejo scopes, grant TTLs and human-comment distinction.
5. Secret broker backend and grant format (resolved by [ADR 0008](0008-secret-broker-boundary.md)): local encrypted storage or explicit Vault KV v2, 60-second default/300-second maximum one-time grants, private-file process boundary and result/output redaction.
6. Docker Sandboxes execution backend (resolved, ADR 0004): verify the `sbx` runtime interface and define the per-attempt sandbox profile schema (writable allowlist, read-only runtime, default-deny egress).
7. Comment trigger grammar: authorized actors, deduplication, `/explain`/`/review` behavior and loop prevention.
8. Planning/review output and context budgets, and how proposed requirement changes become separate reviewed changes.
9. Change-delivery readiness (resolved by [ADR 0009](0009-change-delivery-queue.md)): explicit `plan-approval.yaml` marker, task metadata grammar, per-project concurrency/conflict keys, authorized merge identity and blocker schema.
10. Dogfooding scope: the first real platform-delivered change and the human review boundary.
11. Native knowledge model schema (ADR 0005): the platform-owned knowledge schema, the web-UI/agent query interface, and the OpenSpec adapter mapping.
12. Question escalation (ADR 0006): tier-one read-only answering roles, the escalation trigger, and deduplication/loop prevention.
13. Agent session and publish loop (resolved by [ADR 0011](0011-agent-session-and-publish-loop.md)): worker-owned OpenCode sessions, worker-only branch publication, clean-tree validation, in-sandbox `validation.preCommit` fix loop and non-retryable fix-limit result.

Resolved M0/M1 decisions remain in the archived change records. Record an ADR for each consequential choice, with context, decision, consequences and evidence. [ADR 0001](0001-project-supplied-agent-runtime.md) records runtime ownership, [ADR 0007](0007-project-bot-credential-boundary.md) the bot boundary, [ADR 0008](0008-secret-broker-boundary.md) the secret broker boundary, [ADR 0009](0009-change-delivery-queue.md) change-delivery readiness, concurrency, merge and blocker schema, [ADR 0010](0010-product-test-coverage-gates.md) coverage baselines, critical-package floors and stabilization gates, and [ADR 0011](0011-agent-session-and-publish-loop.md) the worker-owned session, publication, pre-commit and fix-limit loop; the [archived M0/M1 design](../../openspec/changes/archive/2026-12-03-bootstrap-control-plane/design.md) records the earlier proposal.
