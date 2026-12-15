# Proposal

## Why

The manual lifecycle and the M2–M4 plan assume OpenSpec as the only spec/knowledge schema, native/systemd sandboxing, and several human touchpoints. The target is a full agent code factory: humans author only specs (directly in-repo, or via a product-agent task that opens a PR), agents draft proposals, tasks, implementation and review, and humans interrupt only to validate PRs and answer questions the specs cannot resolve. Reaching that needs a platform-native configurable knowledge model (OpenSpec becomes one adapter), a portable Docker Sandboxes execution backend, and a two-tier question-escalation path.

## What Changes

- **Operating model.** Human-authored specs are the only mandatory human input. A spec enters the repo either directly, or through a "product agent" task that drafts it and opens a PR for human validation. Agents then draft the proposal, decompose tasks, implement, and review. Human interrupts are PR validation and answers to escalated questions.
- **Two-tier question escalation.** A coding agent's question goes first to a product/role model (another agent, e.g. `requirements-analyst`) that answers from the specs. Only when the specs are inconsistent or silent does the question reach a human, via a PR comment (Telegram later).
- **Execution backend — BREAKING.** Docker Sandboxes (the `sbx` / `docker sandbox` microVM runtime) becomes the execution backend for both operator-machine and control-plane runs, replacing the native/systemd-first direction in `scope.md` and the open bubblewrap-vs-systemd decision. One in-repo sandbox definition drives both modes.
- **Knowledge model.** Define a platform-native, configurable knowledge/spec/task schema that the web UI and agents can query; OpenSpec becomes one provider/adapter behind it rather than the schema itself.
- **Re-plan.** Supersedes `03-confined-agent-execution`; re-scopes `08-planning-review-agents` and `09-review-comment-triggers`. `01`, `02`, `04`, `05`, `06`, `06a` and `07` remain valid.

## Capabilities

None. This is a direction iteration (`skip_specs: true`): it updates product and architecture documentation and records architecture decisions, but implements no spec-level behavior. Follow-on iterations add behavior specs for the native knowledge model, Docker Sandboxes execution, and question escalation.

## Impact

Affected documents: `docs/product/vision.md`, `docs/product/scope.md`, `docs/product/governance.md`, `docs/governance/policy.yaml`, `docs/architecture/isolation-and-environments.md`, `docs/product/roadmap.yaml`, `project.yaml`, `docs/decisions/`. Superseded/re-scoped iterations: `03` (archive), `08` and `09` (re-scope). It requires human review because it changes the security boundary around untrusted project commands, the approved scope (sandbox backend, knowledge model), and the governance touchpoints. Exclusions: control-plane ownership of scheduling/leases/approvals, Forgejo and Actions Runner as external review, and the secret broker are unchanged.
