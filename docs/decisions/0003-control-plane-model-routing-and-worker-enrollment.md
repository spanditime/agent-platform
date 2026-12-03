# ADR 0003: Control-plane model routing and worker enrollment

Status: proposed for human Git review (2026-12-03). The decisions were reviewed for completeness against the implemented behavior on 2026-12-03; human approval through Git remains pending.

## Context

The fixture worker previously required `AP_WORKER_MODEL` and a worker-local model credential. That coupled a worker deployment to one provider and model, while the installation operator owns provider access and project model policy. The control plane already owns PostgreSQL, claims, leases, approvals and integration decisions. Provider connections, model choice and worker identity therefore belong on the control plane, not in a managed repository or worker deployment.

The implemented profile is `disposable-fixture` over loopback. Production worker transport, host isolation and deployment enablement remain separate decisions.

## Decision

### Persistence and trust boundary

The control plane stores one encrypted ChatGPT browser connection, encrypted OpenAI-compatible API connections, and an administrator-managed catalog of stable model IDs. Each project maps `planning`, `development` and `bugfix` to those IDs. A managed repository declares only a workload kind. A claim resolves the current mapping, pins catalog, mapping, provider-connection and model revisions on the attempt, and sends the provider and model names to the worker. There is no worker-to-model binding.

ChatGPT access and refresh tokens and OpenAI-compatible API keys are encrypted at rest. Provider and model reads expose metadata only. Claims carry no real provider credential. Task definitions reject model, provider, endpoint and credential fields.

An administrator creates a pending worker and gives it a one-time enrollment token. Enrollment validates its runtime and isolation capabilities and returns a separate per-worker token. The control plane stores token hashes, not token values. It authenticates claims by worker ID and attempt updates by owner and fencing token. Pause stops new claims; revocation blocks requests; rotation replaces the token hash immediately.

The control plane encrypts provider credentials with a key generated or imported through its loopback administrator settings page. It stores that key in a private state file, outside PostgreSQL and Git. The old `AP_CHATGPT_CREDENTIAL_KEY` runtime setting remains compatible. The fixture claim gives a random attempt-scoped inference grant and loopback URL to the worker. The control plane proxies ChatGPT Responses or compatible Chat Completions calls using the real credential while enforcing the pinned model, active lease, streaming, and a request count limit. Project-pinned OpenCode receives only the inference grant. The worker keeps its own token in an operator-managed 0600 secret file, outside Git and Nix derivations.

### Transport

Provider credentials never leave the control plane. The worker receives an attempt-scoped inference grant and a loopback proxy URL only. The proxy is restricted to the authenticated worker's active attempt, the pinned model and a bounded number of requests. The Git service credential follows the same rule: the control plane brokers loopback Git smart HTTP using its private Forgejo authorization, while the worker receives only an attempt-scoped Git grant and the `ap-<jobId>` push scope.

The current transport requires loopback. Claims fail with an explicit configuration error when the listen address is not `127.0.0.1`, when a provider is missing or disabled, or when required credentials are unavailable. A production profile requires separate confidential-transport and isolation review before any credential-bearing claim can be sent to a network worker.

### Rotation and revocation

An administrator rotates or disables an API provider through the administrator API or settings page. The connection revision is pinned on each attempt, so an existing attempt grant cannot silently use a later connection revision. Disabling the provider prevents new claims; the proxy refuses further calls when the active connection is unavailable. ChatGPT refresh updates the stored credential revision; sign-out prevents further token use. The encryption key cannot be replaced while an encrypted ChatGPT connection or API provider exists without a successful recovery import that decrypts every stored credential.

Worker token rotation replaces the stored hash atomically and shows the replacement once. Revocation clears the hash and rejects all subsequent worker requests. A paused or revoked worker cannot receive new claims; an outstanding lease is left to expire or fail closed into reconciliation rather than being silently reassigned. A Forgejo service-token rotation or revocation blocks new Git grants and publication until the control plane's private authorization file is replaced and the process restarts.

### Rollback

Rollback uses the prior package revision and fixture configuration. Do not downgrade PostgreSQL after new catalog, mapping, provider or worker records have been written without a reviewed migration. Revoking a worker or disabling a provider is the supported operational rollback; removing rows is not assumed safe. The deployment worker remains disabled, so a rollback of this fixture does not expose a production execution path.

### Claim and delivery boundary

A claim resolves the project mapping and provider revision in one transaction. Missing mappings, disabled models or unavailable credentials leave the task unclaimed and return an actionable configuration error; there is no implicit default model. The worker invokes project-pinned OpenCode with the claim-selected model and attempt grant. CI and human approval remain external to the worker: worker output cannot satisfy the Forgejo Actions check or the exact-head approval required for an observed merge.

## Consequences

This slice supports ChatGPT sign-in, compatible API connections such as DeepSeek, and the disposable loopback worker profile. An operator must open the browser on the control-plane host or use a local port forward for the `127.0.0.1` callback. The inference grant is visible to project code during an attempt, but cannot reveal the real provider credentials. Production worker enablement needs separate transport and isolation review. Rotation or disconnect prevents subsequent proxy requests; running attempts reconcile through the lease protocol. Database rollback after writing new records requires a reviewed migration.

## Review coverage

- **Persistence:** encrypted ChatGPT credentials, encrypted API keys, versioned catalog records, project mappings, worker token hashes and pinned attempt revisions are covered above.
- **Transport:** loopback-only claim delivery, attempt-scoped inference grant, bounded proxy and Git broker boundary are covered above.
- **Rotation:** provider revision pinning, ChatGPT refresh/sign-out, worker rotation/revocation, and Git service-token replacement are covered above.
- **Rollback:** package/fixture rollback, database migration caution, provider disablement and worker revocation are covered above.
- **Evidence:** behavior is recorded in the [model-catalog spec](../../openspec/changes/control-plane-model-catalog/specs/model-catalog/spec.md), [worker-registration spec](../../openspec/changes/control-plane-model-catalog/specs/worker-registration/spec.md), [interface evidence](../knowledge/chatgpt-worker-interface.md), and the change [changelog](../../openspec/changes/control-plane-model-catalog/changelog.md).
