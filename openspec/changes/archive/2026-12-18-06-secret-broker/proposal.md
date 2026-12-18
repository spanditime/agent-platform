# Proposal

## Why

Automated tests against external services need credentials, but the repository must not contain them and the coding model must not receive them. Today the fixture uses environment files and loopback mocks; there is no controlled way to give a test job a project-scoped external-service secret for the duration of a run. A GitLab-runner-like secret store and short-lived grant model is needed before real integration tests can run through the platform.

## What Changes

- Add project- and environment-scoped secret definitions with versioned values stored encrypted by the control plane. Reads return metadata only, never plaintext. Secrets include agent-runtime credentials — API tokens, MCP tokens and provider credentials — referenced by name in the project agent policy and delivered as short-lived grants.
- Let a job or test step request a short-lived secret grant by reference. The grant is bound to the project, job, environment, secret version and expiry, and is audited.
- Keep secrets out of repository files, task definitions, CI configuration, agent prompts, workspace files, logs and durable results by default. A coding agent SHALL NOT receive a secret unless an approved test step explicitly requests it.
- Support optional external secret backends such as Vault or SOPS-encrypted files, with fail-closed behavior and no silent fallback to an in-memory or fake value.
- Add rotation, revocation, last-used metadata and redaction tests. Revoking a secret or version stops new grants immediately.
- Add an operator view of secret references and grant history without values.

This proposal is planning only. No secret manager or grant broker exists yet; the current fixture uses disposable local secrets. External backend support is newly proposed.

## Capabilities

### New Capabilities

- `secret-broker`: project/environment secret storage, short-lived grants for tests, optional external backends and audit.

### Modified Capabilities

None. Existing isolation and integration requirements remain authoritative.

## Impact

Affected areas are PostgreSQL storage, encryption, API, worker/test adapters, the admin console, Forgejo Actions integration, fixtures and documentation. It requires human Git review because it introduces a new secret boundary and external backend integration. Source targets: `docs/architecture/isolation-and-environments.md`, `docs/architecture/execution-and-integration.md`, `docs/product/roadmap.yaml` M2, and `docs/governance/policy.yaml` GOV-013/GOV-014.
