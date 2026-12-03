# Design

## Context

The control plane currently requires `AP_ADMIN_TOKEN` and authorizes administrative calls with a bearer token comparison. A loopback settings page covers the ChatGPT credential key, providers, models and project mappings. Worker and project setup remain CLI-driven. The accepted model-catalog and worker-registration specs already define safe key handling and worker credentials; this change adds the human account and console around them.

## Bootstrap trust boundary

First boot is the only unauthenticated administrative moment. The design uses two proofs:

1. **Loopback by default.** The first-boot flow is served only when the listener is `127.0.0.1`.
2. **One-time bootstrap secret.** A non-loopback installation must present a bootstrap secret generated at startup and written to operator-only output or a private file. The secret is single-use and invalidated after the first administrator exists.

If `AP_ADMIN_USER` and `AP_ADMIN_PASSWORD` are supplied, startup can create the first administrator without the interactive flow. This mirrors the PostgreSQL Docker initialization pattern. If the password is omitted, generate a high-entropy password, print it once, and require a change at first sign-in. Never overwrite an existing administrator and never print the password on later starts.

## Data model

New tables (names illustrative):

- `admin_users`: id, username, password hash, disabled, created_at, last_login_at, password_changed_at.
- `admin_sessions`: id, user_id, session hash, created_at, expires_at, revoked_at, csrf_secret_hash.
- `bootstrap_state`: singleton row recording whether the first administrator was created and how (interactive or environment).
- `admin_audit`: actor, action, target, revision, timestamp.

Only hashes of session and CSRF secrets are stored. The password hash uses Argon2id with parameters recorded with the hash for future upgrades.

## Session and API authentication

- Browser sessions use an HTTP-only, SameSite=Lax or Strict cookie. `Secure` is set when the console is served over TLS.
- State-changing requests require a CSRF token bound to the session. The token is delivered to the page and never stored in a URL.
- Sensitive actions (credential-key generation/import, provider rotation, worker revocation) require a recent re-authentication.
- Automation does not use administrator sessions. Project bots get scoped API keys in `05-project-bot-credentials`; an optional administrator API key can be added later with explicit scopes.
- The legacy static `AP_ADMIN_TOKEN` remains only as a fixture/transition path and is not the normal console or production path.

## Setup sequence

1. Create the first administrator (interactive or environment).
2. Confirm database readiness and migrations.
3. Establish the credential-encryption key.
4. Connect ChatGPT or an OpenAI-compatible provider.
5. Register a catalog model and verify its connection revision.
6. Register the project with an exact stable revision.
7. Map required workload kinds to capable models.
8. Register a worker UUID/token and activate it.
9. Configure Forgejo publication, branch protection and webhook ingress.
10. Configure project bots and optional secret references.
11. Run one bootstrap task and verify the PR, CI, approval and merge gates.

The console reads back persisted state; client-side success is not evidence.

## Credential inventory

| Purpose | Storage | Displayed | Replacement rule |
| --- | --- | --- | --- |
| Administrator password | Argon2id hash | No | Change through authenticated flow |
| Session secret | Hash in PostgreSQL | Cookie only | Expire/revoke |
| Bootstrap secret | Hash or private file | Once | Invalidated after first admin |
| Credential-encryption key | Private file or runtime environment | Status only | Generate only when absent; import must decrypt all connections |
| Provider API key | Encrypted in PostgreSQL | No | Rotate through provider update |
| Forgejo service token | Private runtime file | No | Replace file; restart verifier |
| Forgejo webhook secret | Runtime configuration | No | Must differ from authentication tokens |
| Worker UUID/token | UUID and token hash in PostgreSQL; private worker file | Token once | Rotate/revoke |
| Project bot API key | Hash in PostgreSQL | Once | Rotate/revoke |

## Recovery

- Locked-out administrator: a local operator can use a CLI recovery command or a new one-time bootstrap secret only when the database has no active administrator; this is an explicit, audited operation.
- Lost encryption key: stored provider connections are unrecoverable; the console reports this and requires reconnecting providers.
- Lost worker token: rotate through the console; the old token stops authenticating.
- Console unavailable on a non-loopback address: the API remains unchanged, and the operator must expose the console through an approved TLS/session setup.

## Open research

- Choose Argon2id parameters for the deployment target and record them with each hash.
- Decide whether to require WebAuthn/TOTP in the first implementation or keep it as a follow-up.
- Verify CSRF behavior for a cookie session and reverse-proxy TLS termination.
- Decide how the CLI recovery command authenticates a local operator without reintroducing a static token.

## Alternatives considered

- Keep the static admin token and build a UI over it: rejected because it preserves shared-secret distribution and gives no attribution.
- Use only an external identity provider: deferred because self-hosted first boot must work without one.
- Store the admin password in an environment variable permanently: rejected; environment provisioning is only for first boot.
