# Design

## Context

The platform already encrypts provider and ChatGPT credentials in PostgreSQL and gives workers attempt-scoped inference and Git grants. It has no general secret store, no project/environment secret references, and no broker for external-service test credentials. Fixtures use local files and mocks.

## Trust boundary

- Administrators manage secret definitions through the session-authenticated console.
- Jobs and approved test steps request grants with their own job/attempt credential.
- A grant is bound to project, environment, secret version, job, purpose and expiry.
- The coding agent is outside the secret boundary by default. A test step may receive a grant, but the agent transcript, workspace and result must not contain the value.
- External backend credentials stay in control-plane runtime configuration, not in the grant.

## Data model

- `secret_scopes`: project and optional environment.
- `secrets`: id, project_id, environment_id, name, state.
- `secret_versions`: secret_id, version, ciphertext or external reference, created_at, revoked_at.
- `secret_grants`: id, secret_version_id, job_id, attempt_id, purpose, expires_at, revoked_at.
- `secret_audit`: actor, action, secret, version, job, timestamp, outcome.

Values are encrypted with the control-plane credential key or held by an external backend. Metadata-only reads never decrypt.

## Grant flow

1. A job or test step names a secret reference and purpose.
2. The control plane authorizes the job, project, environment and reference.
3. The control plane resolves the version from local encrypted storage or the external backend.
4. It issues a short-lived grant bound to the step. The value is delivered only to the approved process boundary, not to the agent context.
5. Expiry, job completion or revocation invalidates the grant.
6. The audit record is written without the value.

## Redaction

The worker and test runner treat secret values as sensitive: they are not passed in process arguments, not written to result JSON, and not included in logs. A streaming redactor replaces known values with `[REDACTED]`. If a secret cannot be redacted reliably, the step fails rather than recording it.

## External backends

The first local backend can reuse the control-plane encryption key. Optional backends:

- **SOPS-encrypted files** for simple deployments.
- **Vault** or another API-based backend for multi-environment installations.

Backend selection is explicit. An unavailable or misconfigured backend fails the grant; there is no silent fallback to plaintext or fake values.

## Recovery

- Lost encryption key makes local secret values unrecoverable; the console reports this and requires re-provisioning.
- Revoked versions stop new grants; existing grants expire at their bound time.
- If the external backend is unavailable, affected jobs fail closed.
- If the control plane restarts, grants and audit records remain in PostgreSQL.

## Open research

- Decide whether the first implementation is local encrypted storage only or includes SOPS/Vault.
- Verify that Forgejo Actions can receive a short-lived grant without exposing it in workflow logs.
- Decide whether secret grants are delivered as environment variables, files or a local broker socket. Files with mode 0600 are the likely first choice.
- Record the backend, grant format and redaction boundary in an ADR.

## Alternatives considered

- Store secrets in repository variables: rejected because the agent and repository readers can see them.
- Give the whole worker a project secret set: rejected because the coding agent could read it.
- Use only environment files managed by the operator: rejected because it has no grant, audit or revocation semantics.
