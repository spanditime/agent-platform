# Proposal

## Why

Review feedback currently lives in Forgejo comments and must be copied into a new task by hand. The platform should listen to request and issue comments, load the relevant context, and launch bounded automated work on explicit commands such as `/explain` and `/review`. When a reviewer requests changes, the agent should receive that context and produce a corrected revision instead of ignoring it.

## What Changes

- Ingest authenticated Forgejo request/issue comments and recognize explicit commands. Unknown or ambiguous comments SHALL NOT start work.
- Add `/explain` to explain why the implementation or spec is the way it is, citing the relevant requirement, change and code paths without editing files.
- Add `/review` to launch the code/spec review roles from `08-planning-review-agents` on the current revision.
- On a `Request Changes` review, create a correction attempt for the same task with the new review context. The correction attempt SHALL rebase or reconstruct onto the current stable/development base unless the task is explicitly a speculative or discovery task.
- Add a question-escalation trigger (tier two of question resolution): when the tier-one product/role model from `08-planning-review-agents` cannot answer a coding agent's question from the specs (inconsistency or silence), escalate it to a human as a PR comment, deduplicated so the same gap is not asked twice.
- Load the request/issue body, comments, diff, accepted specs and prior attempt evidence into a bounded context. Deduplicate events and prevent bot-comment loops.
- Keep human approval and merge authority unchanged. A command cannot approve, merge or bypass CI.
- Surface triggered runs and their status in the request view and admin console.

This proposal is planning only. It depends on the planning/review agents, project bot identity and project agent policy. Speculative and discovery rebase exceptions are planned with M4.

## Capabilities

### New Capabilities

- `review-comment-triggers`: authenticated comment commands, review-context loading, requested-change correction attempts and rebase behavior.

### Modified Capabilities

None. Existing integration gates remain authoritative.

## Impact

Affected areas are Forgejo webhook ingestion, event inbox, task creation, context loading, worker retry/rebase, bot comments and the admin console. It requires human Git review because it lets external comments start automated work. Source targets: `docs/architecture/execution-and-integration.md`, `docs/architecture/scheduling-and-workers.md`, `docs/product/roadmap.yaml` M4, and `docs/governance/policy.yaml` GOV-004/GOV-005/GOV-012.
