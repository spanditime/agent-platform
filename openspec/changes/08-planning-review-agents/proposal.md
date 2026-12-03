# Proposal

## Why

Coding agents should not be the only automated reviewers. A planning model can explore the project, compare an implementation with its specs and produce a structured review before a human spends time on it. This is also how the platform can explain why a change exists and where a requirement is ambiguous, without letting a coding model rewrite the requirement.

## What Changes

- Add planning and review roles: project explorer, code reviewer and spec reviewer. These roles are read-only and require model capabilities such as `planning`, `review`, `long-context` and `structured-output`.
- Allow an on-demand exploration task to index the approved revision, relevant specs and change directories, then return structured findings, open questions and proposed follow-up changes. It SHALL NOT edit code or accepted requirements.
- Add automated code review that loads the change diff, task, accepted specs and review comments, then produces findings with severity, evidence and suggested remediation.
- Add spec review that checks whether the implementation and change match the accepted requirements, and reports drift, ambiguity or missing scenarios.
- Persist findings as task/spec issues or request comments for human resolution. Review roles cannot approve, merge or change protected paths.
- Apply the existing role/model capability enforcement, budgets and read-only tool scopes.

This proposal is planning only. It follows the first dogfooded change and depends on the project agent policy and bot identity work. It does not add a new model provider.

## Capabilities

### New Capabilities

- `planning-review-agents`: read-only exploration, code review and spec review roles with structured findings.

### Modified Capabilities

None. Existing role/model policy and integration gates remain authoritative.

## Impact

Affected areas are role definitions, project agent policy, model capabilities, task submission, review adapters, issue/comment storage and the admin console. It requires human Git review because it introduces new automated review authority and model usage. Source targets: `docs/product/governance.md`, `docs/architecture/execution-and-integration.md`, `docs/product/roadmap.yaml` M3, and `docs/governance/policy.yaml` GOV-004/GOV-009.
