# Proposal

## Why

M0 established the repository and verified the original disposable interfaces. The M1 roadmap calls for one API-submitted task to run through a worker, produce a PR, pass independent CI, receive human review, and reach an observed merge. After the worker switched from the historical OpenCode mock to a control-plane-selected ChatGPT model, the current fixtures verify the worker failure path and the PR gate separately; they do not prove that one worker-produced commit reaches a PR. This change plans the remaining iterations to close that gap.

## What Changes

- Reconcile the M0 evidence and M1 status against the current code, marking the historical OpenCode delivery as prior fixture evidence and the ChatGPT/OpenCode delivery as pending verification.
- Document and exercise a repeatable local setup for PostgreSQL, Forgejo, Actions Runner, the control-plane API, the ChatGPT settings page, project model mapping, and runner-style worker enrollment.
- Configure one dedicated Forgejo service-user token as a control-plane runtime secret. Use that identity for authenticated repository clone/fetch/pull and branch push, and for control-plane PR API operations; set the same user identity explicitly as the author and committer of worker-produced commits.
- Submit one explicitly marked bootstrap task through the API, have the enrolled worker claim and execute it with the project-pinned OpenCode runtime, and capture a committed fixture change. This is M1 bootstrap submission, not the continuous dependency scheduler planned for M2.
- Publish the worker-produced branch as a draft PR, observe independent CI and human approval, then reconcile the exact reviewed head through merge. Retain restart, duplicate-event, fencing, and unauthorized-merge checks.
- Update the relevant change logs, API/runbook documentation, and roadmap status only from verified evidence. Keep the deployment worker disabled until its execution profile and credential transport receive separate review.

## Capabilities

### New Capabilities

None. This change completes and verifies the behavior already proposed in `bootstrap-control-plane` and `control-plane-model-catalog`.

### Modified Capabilities

None. No new externally observable requirement is introduced; this is a delivery and verification plan, so this change sets `skip_specs: true`.

## Impact

Affected areas are the control-plane and worker fixtures, OpenCode adapter, project flake, API and deployment documentation, OpenSpec change logs, and M1 roadmap evidence. M0 remains completed. M1 remains pending an end-to-end worker-produced PR and human Git review. The control plane, not n8n or the worker, continues to own claims, leases, approvals, and integration decisions. Source targets: `docs/product/roadmap.yaml` M0/M1, `docs/product/goals.yaml` G1/G2/G4/G5, `docs/architecture/api.md`, `docs/architecture/execution-and-integration.md`, and `docs/governance/policy.yaml` GOV-002/GOV-004/GOV-005/GOV-009/GOV-010. This proposal requires human Git review before its material roadmap or architecture changes are integrated.
