# Proposal

## Why

The implemented fixture worker requires `AP_WORKER_MODEL`, coupling a worker deployment to one provider model. Provider connections and model choice depend on the platform installation, so they belong in control-plane settings rather than worker or managed-repository configuration.

## What Changes

- Add a control-plane-managed ChatGPT browser connection and administrator-managed OpenAI-compatible API connections, including DeepSeek. The first compatible API path uses OpenCode's Chat Completions provider. Ollama discovery remains future work.
- Add control-plane project settings that map workload kinds to catalog model IDs. Repository tasks declare a workload kind, such as planning, development, or bugfix, without naming a provider, model, or credential.
- Replace shared-token self-registration with administrator-created worker identities, one-time enrollment credentials, per-worker authentication, capability reporting, and pause/revoke controls.
- Resolve the project and workload-kind mapping when the control plane issues a claim; record the selected model and mapping revisions on the attempt.
- **BREAKING:** remove `AP_WORKER_MODEL` from the worker service contract. A claim carries the resolved provider/model and an attempt-scoped inference grant. Project-pinned OpenCode executes the claim; workers cannot choose a model independently.
- Fail claims when a mapping is missing or its model or provider connection is unavailable. Keep the fixture-only execution profile and deployment worker disabled until this flow is implemented and verified.

## Capabilities

### New Capabilities

- `model-catalog`: Control-plane ownership of provider connections, approved models, per-project workload mappings, credential resolution, and claim-time selection.
- `worker-registration`: Control-plane worker enrollment, identity, authorization, capability reporting, and lifecycle management.

### Modified Capabilities

None. `openspec/specs/` currently contains no accepted capability specs; the M1 worker-management change remains a proposal and specifies fenced execution but not secure enrollment.

## Impact

This is newly proposed behavior extending the approved target in `docs/product/governance.md` (role-selected models, no hardcoded provider or model IDs), `docs/product/project-contract.md` (workload kind), and `docs/architecture/scheduling-and-workers.md` (control-plane claims and worker capabilities). M1 remains implementation-complete pending review; this is a follow-on application blocker, not delivered M1 behavior. It affects control-plane project settings, task validation, provider/model and worker APIs, PostgreSQL metadata, worker runtime invocation, NixOS environment-file guidance, fixture tests, and deployment documentation. It does not add provider SDKs to the control plane, production isolation, or a new execution profile. The identity and credential trust boundaries require human Git review under GOV-001, GOV-003, and GOV-013 before implementation.
