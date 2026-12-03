# Tasks

## 1. Secret storage and metadata

- [ ] 1.1 Add project/environment secret scopes, secrets, versions and encrypted values with forward-compatible migrations. Reuse the control-plane credential key or an approved external backend. Add PostgreSQL tests for creation, versioning, revocation and metadata-only reads; update `docs/architecture/domain-and-persistence.md` and `changelog.md`.
- [ ] 1.2 Add administrator list/detail/create/rotate/revoke operations. Never return plaintext from list, detail or status. Add tests for unauthorized access and redaction.

## 2. Grant broker

- [ ] 2.1 Add a job/test-step secret-grant endpoint bound to project, environment, secret version, job/attempt and expiry. Add tests for valid grant, wrong project, expired grant, revoked version and repeated use.
- [ ] 2.2 Deliver the value only to the approved process boundary and keep it out of agent prompts, workspace files, process arguments, logs and durable attempt results. Add a redaction test where a process prints the value.
- [ ] 2.3 Record audit events for secret creation, rotation, revocation and grant use without values. Ensure audit survives restart and is idempotent.

## 3. External backend

- [ ] 3.1 Add an explicit backend selector for local encrypted storage and one optional backend such as SOPS files or Vault. Fail closed when the backend is unavailable or returns an unapproved version.
- [ ] 3.2 Verify the selected backend's authentication and version behavior in a disposable fixture. Document the evidence, backend credential boundary and skipped external checks.

## 4. Integration and console

- [ ] 4.1 Add secret reference and grant-history views to the admin console without values. Integrate with the session/CSRF model.
- [ ] 4.2 Add an external-service test fixture that requests a short-lived grant and verifies the value is absent from the agent transcript, workspace, logs and result.

## 5. Verification and handoff

- [ ] 5.1 Run `task validate:fast`, `task validate:postgres` and the relevant fixture; update `changelog.md` with actual results and material limitations.
- [ ] 5.2 Document the backend choice, grant format and redaction boundary in an ADR.

## Workflow follow-up

- Obtain human Git review of the secret backend, grant boundary and agent-isolation assumptions before implementation.
- After implementation, independent validation and human review, sync accepted behavior and archive this change with its changelog.
