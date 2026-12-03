# Tasks

## 1. Administrator bootstrap and sessions

- [ ] 1.1 Add `admin_users`, `admin_sessions` and `bootstrap_state` with forward-compatible migrations. Add Argon2id password hashing, session issuance, expiry and revocation. Add PostgreSQL tests for first admin, duplicate creation, expired session and revoked session; update `docs/architecture/domain-and-persistence.md` and `changelog.md`.
- [ ] 1.2 Add the first-boot flow with loopback-only default and a one-time bootstrap secret for non-loopback use. Disable the flow after the first administrator. Test remote rejection, replay rejection and second-admin refusal.
- [ ] 1.3 Add default administrator provisioning from `AP_ADMIN_USER`/`AP_ADMIN_PASSWORD`, generated-password-once behavior and never-overwrite semantics. Add startup tests and document the operator-visible output.
- [ ] 1.4 Replace static administrator-token use for console and administrative API requests with sessions plus CSRF protection. Keep the legacy token only where explicitly configured as a fixture/transition path. Test missing CSRF, expired session and re-authentication for sensitive changes.

## 2. Console and setup sequence

- [ ] 2.1 Build the authenticated console shell with sign-in, sign-out, session status and first-run checklist. Keep secrets out of local/session storage, URLs and rendered HTML. Add HTTP-level tests and record manual browser steps.
- [ ] 2.2 Add setup-status reads for database, credential key, providers, models, mappings, workers, Forgejo and webhooks. Return configured/unavailable status only; add empty, partial, invalid and complete installation tests.
- [ ] 2.3 Add project, provider, model, mapping and worker management flows over the existing domain rules. Verify duplicate creation, invalid mapping, disabled model and unauthorized access. Update `docs/architecture/api.md` and the operator walkthrough.

## 3. Credential safety

- [ ] 3.1 Preserve the generate-only-when-absent and import-must-decrypt-all key lifecycle. Add regression tests for existing key, wrong imported key and successful recovery; update the credential inventory in `docs/knowledge/`.
- [ ] 3.2 Reject detectable credential-purpose collisions and ensure no console response, log or page contains a password, session secret, provider key, encryption key, worker token, Forgejo token or webhook secret. Add redaction tests.
- [ ] 3.3 Document the local recovery path for a locked-out administrator without reintroducing a permanent static token.

## 4. Verification and handoff

- [ ] 4.1 Document the complete first-run sequence, bootstrap proofs, recovery paths and skipped checks in `docs/knowledge/`. Link it from the README and API contract.
- [ ] 4.2 Run `task validate:fast`, `task validate:postgres` and `git diff --check`; update `changelog.md` with actual results and material limitations.

## Workflow follow-up

- Obtain human Git review of the first-boot trust boundary, session model and legacy token transition before implementation.
- After implementation, independent validation and human review, sync accepted behavior and archive this change with its changelog.
