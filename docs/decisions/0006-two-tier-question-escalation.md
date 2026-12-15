# ADR 0006: Two-tier question escalation

Status: proposed for human Git review (2026-12-15).

## Context

A coding agent should not interrupt a human for a question the specs already answer. The code-factory operating model wants humans answering only genuine spec gaps or inconsistencies, and wants the coding agent's questions resolved as autonomously as possible.

## Decision

Route a coding agent's ambiguity first to a product/role model — an agent bound to a read-only role such as `requirements-analyst` — that answers from the specs (tier one). If the specs answer it, coding continues. If the specs are inconsistent or silent, the question escalates to a human as a pull-request comment (Telegram later), deduplicated so the same gap is not asked twice (tier two).

## Consequences

- Fewer human interrupts; a growing, queryable record of spec gaps.
- Requires a read-only role boundary for the tier-one model (it must never write code or accepted requirements) and an escalation/loop-prevention rule.
- Folded into the re-scoped `08-planning-review-agents` (tier one) and `09-review-comment-triggers` (tier two escalation).

## Review coverage

- **Boundary:** the tier-one model is read-only; escalation is the only path to a human, and it is recorded and deduplicated.
- **Authority:** an escalation is a question, not an approval; human merge authorization is unchanged.
- **Evidence:** direction captured in `openspec/changes/archive/2026-12-16-10-code-factory-operating-model`; task detail in `08` and `09`.
