# Implementation changelog

Records completed work on this change. Planned work remains in `tasks.md`.

## 2026-12-16 — Secret broker, grants and redaction boundary

- Added migration `000009_project_secrets` (33 application tables total): `secret_scopes`, `secrets`, `secret_versions`, `secret_grants` and `secret_audit` with project/environment scoping, versioned encrypted or external references, hashed one-time grant tokens, revocation/last-used fields and idempotent value-free audit event keys.
- Added `internal/domain/projectsecret` name/environment/purpose/backend validation and bounded grant TTLs (default 60 seconds, maximum 300), plus the explicit `AP_SECRET_BACKEND` selector (`local` default or `vault`) with loopback-only HTTP Vault fixtures and private `0600` token-file configuration.
- Added `internal/adapters/vault` KV v2 client that authenticates with the control-plane-only Vault token, writes monotonic versions, verifies exact version/destroyed metadata on reads and fails closed with no value/token logging.
- Added administrator secret create/list/detail/rotate/revoke/reference/grant-history routes with session/CSRF and recent-reauthentication enforcement. Lists, details, references and grant history return metadata only; stored ciphertext never appears in responses, and Vault versions leave no ciphertext in PostgreSQL.
- Added attempt-bound secret-grant issuance and one-time redemption. `test-step` grants require approved task `testSteps` secret refs; `agent-runtime` grants require the pinned role `secretRefs`. Grants bind project, environment, secret version, job, attempt, purpose, expiry and fencing lease; replay, wrong project/environment, expired, revoked, after-completion, backend-unavailable and unapproved-version cases fail closed and are audited without values.
- Added worker test-step delivery through `internal/worker/secretboundary`: private `0600` files in a private directory outside the checkout, path-only `AP_SECRET_FILE_<NAME>` environment variables, stdout/stderr redaction with `[REDACTED]`, cleanup, and final result JSON redaction before completion. Coding-agent prompts and workspace receive no secret values by default.
- Added console secret create/rotate/revoke, metadata detail, role secret-reference status and grant-history views without values, integrated with session/CSRF and clearing the write-only value input after actions.
- Added PostgreSQL integration tests (`secret_integration_test.go`) covering lifecycle, authorization/redaction, grant boundaries and Vault fail-closed behavior; added domain, Vault adapter and worker redaction tests; added disposable fixtures `tests/fixtures/secrets/external-service.sh` and `tests/fixtures/secrets/vault-kv.sh` to `validate:integration`.
- Documented backend selection, grant format, redaction boundary, evidence and skipped real-Vault checks in [ADR 0008](../../../../docs/decisions/0008-secret-broker-boundary.md) and `docs/knowledge/secret-broker.md`; updated OpenAPI, API/domain-persistence/isolation docs, admin-console knowledge note, project contract and decision indexes.

Validation actually run on 2026-12-16:

- `nix develop --command task validate:fast` — passed (project, specs, contracts, architecture, protected-path hook, Go tests and vet).
- `nix develop --command bash scripts/validate-migrations.sh` — passed (33 application tables).
- `nix develop --command task validate:postgres` — passed, including `TestPostgresSecretBrokerLifecycleAndGrants` and `TestPostgresSecretVaultBackendFailClosed`.
- `nix develop --command task validate:integration` — passed all worker/OpenCode/DeepSeek, pinned Forgejo 17.0.2 (including bot fixture) and new secret fixtures.
- `git diff --check` — passed (also run by `validate:architecture`).

Material limitations and handoff:

- The optional external backend is Vault KV v2; SOPS files were not implemented. The disposable Vault fixture verifies protocol/auth/version/fail-closed behavior against a local KV v2 server; a real Vault cluster, TLS/Host-header policy, namespaces, token renewal/leases and HA were not exercised and remain deployment verification.
- `local` secrets depend on the control-plane credential key; losing the key makes stored versions unrecoverable and requires re-provisioning.
- `agent-runtime` grants are issued and boundary-checked against pinned role `secretRefs`, but automatic wiring into concrete MCP/provider adapter configuration remains follow-on adapter work; coding roles with empty `secretRefs` receive no secret by default.
- The worker still uses the disposable-fixture process profile rather than Docker Sandboxes; the private-file/redaction boundary must be revisited with the approved sandbox backend.
- Live browser automation was not run; HTTP-level tests cover secret console APIs, assets and session/CSRF behavior.
- Human Git review of the secret backend, grant boundary and isolation assumptions, independent validation, spec sync and archive remain required before considering `06-secret-broker` delivered.
