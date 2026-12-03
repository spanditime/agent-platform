# Design

## Context

Forgejo webhooks already enter the control plane's signed event inbox, and the integration gate observes PR/CI/review state. Comments are not parsed. Review feedback is handled manually. The planning/review agents proposal adds read-only review tasks; this change connects explicit comments and review decisions to bounded tasks.

## Trigger model

Only explicit commands start work:

- `/explain` — read-only explanation of the current implementation or spec.
- `/review` — run the configured code/spec review roles on the current head.
- `Request Changes` review — create a correction attempt with the review context.

Everything else is stored as context but does not start a run. Commands are parsed after signature verification and actor authorization. The bot's own comments and automated review comments are ignored.

## Event and task mapping

| Trigger | Task type | Writes | Approval effect |
| --- | --- | --- | --- |
| `/explain` | planning/explain | none | none |
| `/review` | code and spec review | comments/issues | none |
| `Request Changes` | correction attempt | code branch | invalidates old approval |

Events are deduplicated by `(source, event_id)`. A command run is keyed by repository, request, head, command and actor so repeated delivery does not create duplicate tasks.

## Context loading

The context loader includes:

- request/issue body and comments up to the configured budget;
- current diff and base revision;
- linked OpenSpec change and accepted specs;
- prior attempt result, findings and review comments;
- CI and validation evidence.

If the context exceeds the model's declared capability or budget, the run fails with an incomplete-context issue. It does not silently truncate and pretend the review was complete.

## Correction attempt and rebase

A correction attempt is a new attempt for the same task, not a rewrite of the old attempt. It receives the review comments as additional context. For a normal task, the worker rebases or reconstructs onto the current stable/development base, then runs project validation and CI again. A speculative or discovery task keeps its pinned base. Conflicts stop with an issue; the platform does not overwrite human changes.

## Loop prevention and authority

- Ignore comments from the bot identity and from automated review markers.
- Rate-limit commands per request and actor.
- A command cannot approve, merge, bypass CI or change protected paths.
- A correction attempt invalidates approvals for the previous head.
- Human review is required for the new head.

## Recovery

- A failed run leaves the request state unchanged and records a failed trigger.
- A duplicate webhook produces one effective trigger.
- A control-plane restart reconciles in-flight triggers from the inbox.
- If the base moves during correction, the attempt records the base revision and revalidates.

## Open research

- Decide whether `/review` runs both code and spec review or accepts a scope argument.
- Define the comment command grammar and actor authorization (project members, reviewers, bot).
- Verify Forgejo comment webhook payloads and edit/delete behavior.
- Decide how correction attempts interact with M4 speculative descendants and approval invalidation.
- Record the trigger grammar, context budget and rebase policy in an ADR.

## Alternatives considered

- Parse all comments and infer intent: rejected because it would start unbounded work from ambiguous text.
- Reuse the original attempt instead of a correction attempt: rejected because it loses evidence and fencing history.
- Always rebase: rejected because speculative and discovery tasks depend on pinned bases.
