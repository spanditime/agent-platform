# Changelog

## 2026-12-15 — superseded (archived without implementation)

Superseded by `10-code-factory-operating-model`: the execution backend changes from native/systemd (bubblewrap vs systemd, unresolved) to Docker Sandboxes (`sbx` / `docker sandbox` microVM runtime). The per-attempt writable allowlist and default-deny egress semantics (`REQ-ISO-001`…`REQ-ISO-005`) carry into a follow-on Docker Sandboxes execution iteration rather than being implemented here. No implementation work was completed in this change.
