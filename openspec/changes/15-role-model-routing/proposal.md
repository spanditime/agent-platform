# Proposal

## Why

Today the control plane maps one model per workload kind (`PUT /v1/projects/{id}/models/{kind}`). Planning, code review and implementation have very different needs, so a single mapping forces one model on every role. M3 introduces read-only planning and review roles; before those roles are usable the operator needs to assign a more capable model to planning/review and a cheaper one to implementation, per project, without editing code.

## What Changes

- Allow an administrator to select provider, model and settings per agent role and per project through the web API/console, with a deterministic fallback: role override, then workload-kind mapping, then project default.
- Resolve the effective model at claim time from the pinned role; refuse the claim when the selected model is disabled or lacks a required role capability (existing `REQ-ROL-003` boundary).
- Keep provider credentials sealed and never expose API keys in the console/API responses.
- Record an audit trail for routing changes.

This capability is a prerequisite for the M3 planning/review roles and is deferred past the first dogfooded change, which uses the existing workload-kind mapping.

## Capabilities

### New Capabilities

- `role-model-routing`: per-role and per-project provider/model/settings selection with deterministic fallback and claim-time resolution.

### Modified Capabilities

None. The existing workload-kind mapping remains the fallback and remains authoritative for the current bootstrap API.

## Impact

Affected areas are the model catalog/routing API, project registration/policy persistence, claim resolution and the admin console. It requires human review because it changes how a coding model is selected for a role. Source targets: `docs/architecture/api.md`, `docs/product/project-contract.md`, `docs/product/roadmap.yaml` M3, `docs/governance/policy.yaml` GOV-008/GOV-013.
