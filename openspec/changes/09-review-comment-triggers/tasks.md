# Tasks

## 1. Comment ingestion and command grammar

- [ ] 1.1 Extend the signed Forgejo inbox to store request/issue comment events and deduplicate by source event ID. Add tests for duplicate, edited and deleted comments; update `docs/architecture/domain-and-persistence.md` and `changelog.md`.
- [ ] 1.2 Define and implement the `/explain`, `/review` and `Request Changes` trigger grammar with actor authorization, bot-comment rejection and rate limits. Add negative tests for unknown commands and unauthorized actors.
- [ ] 1.3 Implement the question-escalation trigger (tier two): when the tier-one product/role model from `08-planning-review-agents` cannot answer a question from the specs, post a deduplicated escalation comment to the request for a human. Add negative tests for duplicate escalation and bot-comment loop prevention.

## 2. Context loading and review commands

- [ ] 2.1 Implement a bounded context loader for request/issue body, comments, diff, specs, linked change and prior evidence. Enforce model capability and budget; fail with an incomplete-context issue rather than truncating silently.
- [ ] 2.2 Implement `/explain` as a read-only task that cites requirements, change and code paths and does not edit files.
- [ ] 2.3 Implement `/review` using the review roles from `08-planning-review-agents`. Deduplicate reviews for the same head and post findings without changing approval.

## 3. Request Changes correction

- [ ] 3.1 Create a correction attempt on `Request Changes` with the review comments in context. Preserve prior attempt evidence and invalidate prior approval when a new head is published.
- [ ] 3.2 Implement rebase/reconstruction onto the current stable or development base for normal tasks, and keep the pinned base for speculative/discovery tasks. Stop with a conflict issue when rebase is unsafe.
- [ ] 3.3 Add tests for normal correction, speculative correction, moved base, rebase conflict and repeated Request Changes.

## 4. Console and verification

- [ ] 4.1 Show triggered runs, command status and findings in the request view and admin console. Ensure a command cannot approve or merge.
- [ ] 4.2 Add fixtures for `/explain`, `/review`, Request Changes and bot-comment loop prevention.
- [ ] 4.3 Run `task validate:fast`, `task validate:postgres` and the Forgejo fixture; update `changelog.md` with actual results and material limitations.

## Workflow follow-up

- Obtain human Git review of the trigger grammar, actor authorization and rebase policy before implementation.
- After implementation, independent validation and human review, sync accepted behavior and archive this change with its changelog.
