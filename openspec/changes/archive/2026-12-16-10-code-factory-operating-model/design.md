# Design

This iteration records three architecture decisions and the operating model they enable. It implements no code; the ADRs and document updates are the deliverable. Consequential choices are written to `docs/decisions/` as ADRs `0004`–`0006` (see tasks).

## Operating model — "agent code factory"

```
HUMAN authors a spec
   ├─ directly in-repo, or
   └─ via a "product agent" task → agent drafts spec → PR → human validates/merges

spec (merged) ──> agent drafts proposal ──> agent decomposes tasks ──> agent implements
        │                                                                     │
        └────────────── next iteration / change loop ◄────── [PR + CI] ──> HUMAN validates + merges
```

The only mandatory human-authored artifact is the spec. Everything downstream is agent-produced and reaches a human only through a PR or an escalated question. This tightens `GOV-001`/`GOV-002` but preserves the invariant "no agent may authorize its own integration": the merge of the reviewed revision remains a human act.

## Decision 1: Docker Sandboxes (`sbx`) as the execution backend

**Context.** `scope.md` declares native/systemd execution the initial target and containers/VMs optional; open decision #6/#11 left bubblewrap vs systemd unresolved. The code factory needs one sandbox definition that behaves identically when an operator runs an agent locally (audits, hotfixes) and when the control plane launches it in the background.

**Decision.** Use Docker Sandboxes — Docker's microVM runtime for AI coding agents, managed via the `sbx` CLI or `docker sandbox` command — as the execution backend for agent runs. The repository's `project.yaml` declares the sandbox profile (name, image, writable allowlist, network egress allowlist, resource limits); the platform resolves and enforces it, and the operator's machine runs the same profile.

**Consequences.** Stronger, portable isolation than native/systemd; no rootful Docker socket exposed to agents. The writable allowlist and default-deny egress semantics from `03` carry over unchanged. The `sbx` runtime interface (version, image format, resource and network controls) must be verified with dated evidence before implementation relies on it — recorded as a verified fact, not assumed.

## Decision 2: Platform-native knowledge model with OpenSpec as an adapter

**Context.** OpenSpec owns a fixed spec/change schema and CLI. The web UI and agent retrieval need task states (planned/stalled/in-progress), lessons, findings, retrospectives, and task logs that OpenSpec does not model. `project.yaml` already names OpenSpec via `knowledge.specificationProvider`, implying a provider boundary.

**Decision.** Define a platform-native knowledge model (specs, tasks, roadmap, roles, lessons, findings, logs) as the authoritative schema the platform indexes and serves. OpenSpec becomes one provider/adapter that maps its `specs/` and `changes/` into that model, so existing tooling keeps working while the platform owns the schema. The web UI and agent retrieval query the native model, not OpenSpec directly.

**Consequences.** One configurable schema for exploration and retrieval; a gradual migration rather than a big-bang rewrite; the `specificationProvider` abstraction becomes real. Adds a retrieval layer that must respect least privilege — agents may query resolved knowledge, never secrets (the "no credentials in logs/Git" rule is unchanged).

## Decision 3: Two-tier question escalation

**Context.** A coding agent should not interrupt a human for questions the specs already answer. The operating model wants humans answering only genuine spec gaps or inconsistencies.

**Decision.** Coding-agent questions route first to a product/role model (an agent bound to a read-only role such as `requirements-analyst`) that answers from the specs. If the specs answer it, coding continues. If the specs are inconsistent or silent, the question escalates to a human via a PR comment (Telegram later). Escalations are recorded and deduplicated so the same gap is not asked twice.

**Consequences.** Fewer human interrupts; a growing, queryable record of spec gaps. Requires a read-only role boundary and an escalation/loop-prevention rule, folded into the re-scoped `09`.

## Trust boundaries and ownership (unchanged)

The Go control plane still owns scheduling, leases, approvals, and integration decisions. Forgejo and Actions Runner remain external review and independent CI. Secrets stay name-referenced in the repo and resolved by the control-plane secret broker. Nothing here lets an agent authorize its own integration.
