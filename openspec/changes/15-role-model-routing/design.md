# Design

## Context

The control plane currently resolves a claim's model from the project workload-kind mapping and pins the model capability revision. This iteration generalizes resolution to role-first routing so planning, review and implementation roles can use different models, while preserving the existing mapping as a fallback.

## Routing model

Resolution order (deterministic, first match wins):

1. **Role override** — a per-project, per-role assignment of provider + model (+ settings).
2. **Workload-kind mapping** — the existing `project_model_mappings` for the task's workload kind.
3. **Project default** — an optional project-level default model.

An unknown role or a disabled/missing model is rejected at configuration and at claim time with an actionable error; the control plane never substitutes a different model silently. Settings (for example temperature, context/output limits, endpoint) are role-level overrides of the model's defaults and are validated against a bounded schema.

## Storage and API

- Extend the model catalog/routing tables with a per-project, per-role assignment (provider ID, model ID, settings, revision). The existing workload-kind mapping stays for backward compatibility.
- Add admin API endpoints to list/update role routing (reuse the session/CSRF/re-auth and `adminSensitive` boundaries), and an admin console panel. API key values are never returned; only metadata and revisions are exposed.
- Routing changes bump a routing revision that is pinned at claim, so an in-flight attempt keeps the model it claimed.

## Claim-time resolution

Claim resolves the effective model from the pinned role + project routing revision, verifies the model is enabled and satisfies the role's required capabilities, and pins the provider/model/capability/revision into the claim (as today). A mismatch records a task issue rather than substituting a model (existing `REQ-ROL-003`).

## Boundaries

- Provider credentials remain sealed in control-plane storage; the worker receives only the attempt-scoped inference grant.
- The repository cannot override routing; `project.yaml`/role files declare roles, while administrators configure routing in the control plane.

## Open research

- Exact settings schema and which knobs are allowed per provider (temperature, context/output limits, stop sequences).
- Whether role routing is per-project only or also inheritable from a global administrator default.
- How routing interacts with cost/spend attribution once M9 metering lands.
