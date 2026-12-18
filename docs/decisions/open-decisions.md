# Open decisions and assumptions

Status: unresolved. Each decision needs evidence and an ADR before implementation depends on it.

- First-boot administrator trust: loopback-only setup versus a one-time bootstrap secret for remote installs, and the safe recovery path for a locked-out administrator.
- Administrator session model: cookie/CSRF details, TLS termination, password policy, Argon2id parameters and whether WebAuthn/TOTP is required in the first version.
- Project agent policy schema: whether `.agent-platform/agents.yml` is required for every project, how it relates to `.agents/roles`, and how repository hooks are trusted.
- Model capability vocabulary: fixed platform names versus project-extensible names, and how capabilities are recorded per catalog model.
- Bot credential boundary (resolved by [ADR 0007](0007-project-bot-credential-boundary.md)): one bot per project, Forgejo bot-user scopes, 300-second default/900-second maximum Git grants, and bot comments are never accepted as human approval.
- Secret broker backend (resolved by [ADR 0008](0008-secret-broker-boundary.md)): explicit `local` encrypted storage or `vault` KV v2, short-lived single-use grants, private `0600` file delivery outside the workspace and output/result redaction.
- Docker Sandboxes execution backend (resolved by ADR 0004): verify the `sbx` runtime interface (version, image format, resource and network controls) and define the full per-attempt sandbox profile schema (writable allowlist, read-only runtime, default-deny egress).
- Comment trigger grammar and authorization: which actors may run `/explain` and `/review`, how commands are deduplicated, and loop-prevention rules.
- Planning/review output: findings schema, context budgets and how proposed requirement changes become separate reviewed changes.
- Change-delivery readiness and merge continuation (resolved by [ADR 0009](0009-change-delivery-queue.md)): explicit human-committed `plan-approval.yaml` marker, inline task/change metadata grammar, per-project `execution.maxParallelAgents` plus conflict keys, Forgejo `head_commit_id` merge through the configured service identity only after the approved gate, observed human merge on reconcile, and once-only delivery/reconciliation.
- Agent session and publish loop (resolved by [ADR 0011](0011-agent-session-and-publish-loop.md)): worker-owned OpenCode sessions with `--session` resume, agent commits locally with no stable credentials, worker validates clean tree/scope and runs in-sandbox `validation.preCommit` with an `execution.maxFixAttempts` bounded fix loop and a permanent non-retryable result at the limit.
- Dogfooding scope: which real change in this repository is the first platform-delivered change, and which review steps remain manual.
- Native knowledge model schema (ADR 0005): the platform-owned spec/task/roadmap/lesson/finding/log schema, the web-UI and agent query interface, and the OpenSpec adapter mapping.
- Question escalation (ADR 0006): which read-only roles answer a coding agent's question first (tier one), how an unresolved question escalates to a human, and the deduplication/loop-prevention rules.

Source: [numbered M2–M4 proposals](../../openspec/changes/) and [repository decisions index](README.md). Resolved M0/M1 decisions are retained in [`openspec/changes/archive/`](../../openspec/changes/archive/).
