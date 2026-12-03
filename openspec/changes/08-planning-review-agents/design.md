# Design

## Context

The platform can map project workload kinds to models and now proposes role-level capability enforcement. It has no read-only planning or review tasks. Reviews are human-driven in Forgejo, and accepted specs are protected from coding models.

## Roles and capabilities

| Role | Required capabilities | Writes |
| --- | --- | --- |
| Project explorer | `planning`, `long-context`, `structured-output` | None |
| Code reviewer | `review`, `coding`, `structured-output` | Review comments/issues only |
| Spec reviewer | `review`, `long-context`, `structured-output` | Spec issues/comments only |

The project agent policy selects a compatible model per role. The control plane refuses a claim when the model lacks the capability. Review roles run with read-only filesystem scopes and no Git write grant.

## Context loading

Exploration and review tasks load a bounded context from the approved revision:

- task definition and acceptance criteria;
- affected OpenSpec change and accepted specs;
- diff against the declared baseline;
- request/issue body and comments, when the task is triggered by a review event;
- relevant architecture and ADR references;
- test and CI evidence.

The planner returns a structured document: summary, findings, evidence paths, open questions and proposed follow-up changes. Findings are stored as issues or comments; proposed requirement changes are separate changes, never direct edits.

## Review flow

1. A human or trigger requests exploration, code review or spec review.
2. The control plane resolves the role, model, capability revision and budget.
3. The worker prepares a read-only workspace at the exact revision.
4. The model reads the bounded context and returns structured findings.
5. The control plane validates the result, stores findings and posts a summary or comments.
6. A human resolves blocking findings. Approval and merge stay human.

## Trust boundary

- Review roles cannot write code or accepted requirements.
- A review finding is evidence, not an approval.
- The model cannot suppress a finding or mark its own review resolved.
- Bot identities post comments under their project identity; human approval remains separate.

## Recovery and budgets

- A failed review leaves the request state unchanged and records a failed review run.
- Budget exhaustion produces partial findings with an explicit incomplete marker.
- Retries are bounded and idempotent by task/revision.
- Findings survive restart and are deduplicated by issue key.

## Open research

- Decide the structured output schema for findings and proposed changes.
- Verify whether a low-cost local model can perform spec review or only classification.
- Decide how much request/issue comment history fits a bounded long-context budget.
- Record the review-role boundary and output schema in an ADR.

## Alternatives considered

- Let the coding model review its own change: rejected as insufficient independence.
- Let the reviewer edit specs directly: rejected because accepted requirements are human-owned.
- Use only CI checks: insufficient for semantic spec drift and design review.
