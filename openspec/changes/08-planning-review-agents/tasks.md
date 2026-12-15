# Tasks

## 1. Roles and capabilities

- [ ] 1.1 Add project-explorer, code-reviewer and spec-reviewer roles with required capabilities and read-only scopes. Update `.agent-platform/agents.yml`, role schema and model catalog tests. Record the capability vocabulary in an ADR and update `changelog.md`.
- [ ] 1.2 Enforce read-only tool and filesystem scopes for review roles. Add negative tests for code, spec, roadmap and policy writes.
- [ ] 1.3 Add the read-only product/role question-answering model (e.g. `requirements-analyst`) as tier one of question resolution. Verify it answers a coding agent's ambiguity from the specs and never writes code or accepted requirements.

## 2. Context and structured output

- [ ] 2.1 Define a bounded review context loader for task, change, specs, diff, comments and evidence, sourced from the platform-native knowledge model through the OpenSpec adapter. Enforce model context capability and budget, and fail rather than truncating silently.
- [ ] 2.2 Define and validate a structured findings schema with severity, evidence, affected requirement and suggested remediation. Reject malformed model output before any side effect.

## 3. Review tasks

- [ ] 3.1 Add project-exploration task submission and execution. Verify it returns findings and proposed follow-up changes without editing files.
- [ ] 3.2 Add code-review task execution over a request diff and comments. Post findings or a summary without changing approval state.
- [ ] 3.3 Add spec-review execution comparing implementation and change with accepted specs. Report drift, ambiguity and conflicts without choosing a winner.

## 4. Findings and console

- [ ] 4.1 Persist findings as task/spec issues or request comments with deduplication and resolution state. Surface them in the admin console and request view.
- [ ] 4.2 Ensure a human resolves blocking findings and that review output can never become approval or merge evidence.

## 5. Verification and handoff

- [ ] 5.1 Add fixtures for clean review, blocking finding, spec drift, context-budget exhaustion and unsupported model capability.
- [ ] 5.2 Run `task validate:fast`, `task validate:postgres` and relevant fixtures; update `changelog.md` with actual results and material limitations.

## Workflow follow-up

- Obtain human Git review of the read-only role boundary, findings schema and review authority before implementation.
- After implementation, independent validation and human review, sync accepted behavior and archive this change with its changelog.
