# Open decisions and assumptions

Status: unresolved. Each decision needs evidence and an ADR before implementation depends on it.

- First-boot administrator trust: loopback-only setup versus a one-time bootstrap secret for remote installs, and the safe recovery path for a locked-out administrator.
- Administrator session model: cookie/CSRF details, TLS termination, password policy, Argon2id parameters and whether WebAuthn/TOTP is required in the first version.
- Project agent policy schema: whether `.agent-platform/agents.yml` is required for every project, how it relates to `.agents/roles`, and how repository hooks are trusted.
- Model capability vocabulary: fixed platform names versus project-extensible names, and how capabilities are recorded per catalog model.
- Bot credential boundary: one bot per project, Forgejo bot-user scopes, grant TTLs, and how bot comments are distinguished from human comments.
- Secret broker backend: local encrypted storage versus SOPS/Vault, grant delivery format, redaction guarantees and external-service test integration.
- Confined execution backend and policy: bubblewrap versus systemd sandboxing, writable-path allowlist, read-only Nix store and allowed network destinations.
- Comment trigger grammar and authorization: which actors may run `/explain` and `/review`, how commands are deduplicated, and loop-prevention rules.
- Planning/review output: findings schema, context budgets and how proposed requirement changes become separate reviewed changes.
- Dogfooding scope: which real change in this repository is the first platform-delivered change, and which review steps remain manual.

Source: [numbered M2–M4 proposals](../../openspec/changes/) and [repository decisions index](README.md). Resolved M0/M1 decisions are retained in [`openspec/changes/archive/`](../../openspec/changes/archive/).
