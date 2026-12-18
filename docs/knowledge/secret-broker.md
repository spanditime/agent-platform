# Secret broker backend, grant and redaction evidence

Status: implemented in iteration `06-secret-broker`, 2026-12-16, synced into `openspec/specs/secret-broker/spec.md` and archived as `openspec/changes/archive/2026-12-18-06-secret-broker/` (pending human Git review and merge). PostgreSQL integration tests, worker boundary unit tests and two disposable shell fixtures cover the local and Vault backend choices.

## Backend selection and credential boundary

`AP_SECRET_BACKEND` must be `local` (default when unset) or `vault`; any other value is rejected at startup. For `vault`, `AP_VAULT_ADDR` must be `https` (or loopback `http` for fixtures) without userinfo, and `AP_VAULT_TOKEN` or a private absolute `0600` `AP_VAULT_TOKEN_FILE` is required. The Vault token is a control-plane runtime credential only: it is never stored in PostgreSQL, returned in an API response, placed in a grant or written to audit/logs.

- `local` encrypts each version with AES-GCM using the control-plane credential key and associated data `agent-platform-secret-v1:<secretId>:<version>`. `secret_versions.ciphertext` holds the opaque bytes; `external_ref` is null. Losing the key makes existing versions undecryptable; the broker fails closed rather than returning a placeholder.
- `vault` writes/reads KV v2 at `/v1/<mount>/data/<prefix>/<project>/<environment>/<name>`. PostgreSQL `secret_versions` stores `backend='vault'`, `external_ref` path and no ciphertext. Writes must return the expected next version; a different version fails closed with `secret_backend_version_mismatch`. Reads verify `data.metadata.version == expectedVersion`, `destroyed=false`, and a string `value`; authentication failure/unavailability/version mismatch returns an error and no grant consumption occurs.

## Verified behavior

Reproducible fixtures run in `validate:integration` and unit/PostgreSQL tests run in `validate:fast` / `validate:postgres`:

- `tests/fixtures/secrets/vault-kv.sh` verified explicit Vault selection against a disposable KV v2 protocol server: authenticated create/rotate monotonically versioned values, metadata-only API responses and database rows with no ciphertext, `503` fail-closed on unavailable backend and rejected token, `409 secret_backend_version_mismatch` with rollback when the backend reports an unapproved version, successful recovery after failures, and no value or Vault token in responses, logs or `secret_audit`.
- `cmd/control-plane/secret_integration_test.go` verified local encryption/ciphertext separation, rotation/versioning/revocation, list/detail/reference/grant-history metadata without values, admin session/CSRF and recent-auth enforcement, grant binding to fencing token/project/environment/version/attempt/job/purpose/expiry, unapproved role/test-step denial, wrong-token/wrong-project/wrong-environment/repeated-use/expired/revoked/after-completion denial, idempotent audit surviving a new control-plane instance, and Vault version-mismatch fail-closed redemption preserving the grant for later valid use.
- `internal/worker/secretboundary` verified a process that prints the secret to stdout/stderr is redacted to `[REDACTED]` in output and JSON result, the secret file is `0600` in a private directory, and the secret value is not in command arguments.
- `tests/fixtures/secrets/external-service.sh` ran the control plane, worker, mocked inference and OpenCode end to end with a task-approved `testSteps` command that reads `AP_SECRET_FILE_EXTERNAL_API` and prints it to stdout/stderr. The worker redeemed exactly one grant, wrote the private file outside `$PWD` (the checkout), redacted the step output and durable attempt result, removed the boundary directory, and the fixture confirmed the secret value was absent from worker/control logs, inference prompts, workspace/result and audit.

## Limits and skipped external checks

The first external backend is Vault KV v2 only; SOPS files were not implemented. A real Vault server/cluster, TLS verification, namespaces, token renewal/leases and HA were not available in the disposable fixture and remain deployment verification. The worker still runs the disposable-fixture profile rather than Docker Sandboxes; the file/redaction boundary is enforced in process and must be revisited with the sandbox backend. `agent-runtime` grants are supported and bound to declared role `secretRefs`, but wiring them into concrete MCP/provider adapter configuration remains follow-on adapter work. The admin console exposes metadata, reference status and grant history only; live browser automation was not run.
