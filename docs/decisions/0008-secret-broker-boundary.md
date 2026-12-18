# ADR 0008: Secret broker backend, grant format and redaction boundary

Status: implemented in iteration `06-secret-broker`, archived as `openspec/changes/archive/2026-12-18-06-secret-broker/` (pending human Git review and merge). Date: 2026-12-16.

## Context

Automated integration tests need external-service credentials without placing values in repository files, task definitions, agent prompts, workspace files, process arguments, logs or durable attempt results. The control plane already owns provider, worker, bot and encryption-key credentials. The proposal left the first backend, grant delivery format and redaction boundary open.

## Decision

- **Backend selection:** `AP_SECRET_BACKEND` explicitly selects `local` (default when unset) or `vault`. Unsupported values are rejected during configuration validation. `local` stores AES-GCM ciphertext with domain-separated associated data (`agent-platform-secret-v1:<secretId>:<version>`) in `secret_versions` using the existing control-plane credential key. `vault` uses Vault KV v2 over `AP_VAULT_ADDR` with `AP_VAULT_TOKEN` or a private absolute `0600` `AP_VAULT_TOKEN_FILE`, `AP_VAULT_MOUNT` and `AP_VAULT_PATH_PREFIX`; PostgreSQL stores only the version's external KV path and no ciphertext. The backend choice is never stored as a silent fallback: a missing or mismatched credential key, unavailable/auth-failed Vault, or Vault-reported version different from the approved version fails closed with no plaintext or fake value. SOPS files are not selected for the first implementation.
- **Metadata and administration:** administrators require session/CSRF and recent re-authentication for create, rotate and revoke. Lists, details, role secret-reference resolution and grant history return metadata only; plaintext values are never returned by any administrator route. Rotating creates a new version; revoking a version blocks new grants immediately, and revoking without a version disables the secret and revokes all versions. Existing unexpired grants follow their bound expiry; revocation of a grant or job completion prevents future redemption.
- **Grant format:** an attempt with a live lease and matching fencing token requests a grant as its worker. `test-step` purpose requires the secret name in an approved task `testSteps` entry (and optional step name), while `agent-runtime` purpose requires the name in the attempt's pinned role `secretRefs`. A grant is a random 32-byte token returned once, stored only as SHA-256 hash, and bound to secret version, project, environment, job, attempt, purpose and expiry (default 60 seconds, maximum 300). Redemption is a separate `POST /v1/secret-grants/{id}/redeem` with the grant bearer token and returns the value exactly once; reuse, expiry, revocation, attempt/job completion, backend mismatch or unavailability are denied and audited without values.
- **Process boundary and redaction:** the worker never adds secret values to coding-agent prompts, workspace files, process arguments or environment values. For an approved test step it redeems each approved grant, writes a private `0600` file inside a private directory outside the checkout, passes only the path in `AP_SECRET_FILE_<NAME>`, runs the approved command, removes the file, and redacts stdout/stderr plus the serialized durable result using the known values before completion. A process that prints a value yields `[REDACTED]` in logs/result. Coding roles with empty `secretRefs` receive no secret mount or grant by default.
- **Audit:** `secret_audit` records creation, rotation, revocation, grant issuance and redemption/denial with project/environment/name/version/job/attempt/grant/actor/action/target/outcome. Event keys make creation/rotation/revocation/redemption records idempotent; rows live in PostgreSQL and survive control-plane restart; no value is written to secret, bot or admin audit.

## Evidence

Generated and reusable disposable fixtures verified on 2026-12-16:

- `cmd/control-plane/secret_integration_test.go` (PostgreSQL) covers secret creation/versioning/rotation/revocation, metadata-only reads, unauthorized/CSRF denial, approved/unapproved test-step and agent-runtime grants, wrong project/environment, wrong fencing token, one-time/expired/revoked/after-completion redemption, idempotent audit surviving a new control-plane instance, and Vault authentication/version/unavailability fail-closed paths with no ciphertext stored.
- `internal/worker/secretboundary` tests a real process that prints a secret to stdout/stderr, verifying file mode/directory privacy, value absence from arguments and redaction of output and JSON results.
- `tests/fixtures/secrets/external-service.sh` runs the control plane, worker, mocked inference and OpenCode end to end: an approved test step redeems one grant, prints the value, and the worker result/transcript/workspace boundary, logs and audit contain only `[REDACTED]` with no secret value.
- `tests/fixtures/secrets/vault-kv.sh` runs an explicit `vault` backend against a disposable KV v2 protocol server, verifying authenticated writes, monotonic versions, no PostgreSQL ciphertext, fail-closed unavailable/authentication/version-mismatch behavior, recovery after failures, and no value or backend token in responses/logs/audit.

## Consequences and limits

The `local` backend depends on the control-plane credential key: losing that key makes stored secret versions unrecoverable and requires re-provisioning. The Vault fixture verifies the KV v2 protocol against a disposable local server; a real Vault cluster deployment, TLS/Host-header policy, token renewal/leases, namespaces and high availability were not exercised and remain deployment verification. `agent-runtime` grants are issued and bound to declared role `secretRefs`, but automatic delivery into a specific MCP/provider adapter config remains follow-on adapter work; the coding agent receives no secret by default. The disposable-fixture worker still uses process-level isolation rather than the future Docker Sandboxes backend, so the redaction/file boundary must remain fail-closed until the approved sandbox profile is implemented. Human Git review of the backend, grant boundary and isolation assumptions remains required before archiving.

## Alternatives considered

- Store secrets in repository variables or environment files: rejected because the coding agent and repository readers could see them.
- Deliver the whole project secret set to workers: rejected because it violates least privilege and agent isolation.
- Return plaintext from administrator reads: rejected; operators can re-provision through rotation but never read stored values back.
- Silent fallback from an unavailable Vault to local plaintext/storage: rejected; grants fail closed instead.
