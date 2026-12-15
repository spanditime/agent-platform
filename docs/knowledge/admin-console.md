# Administrator console, bootstrap and recovery

Status: implemented on branch `01-admin-console`, 2026-12-15. PostgreSQL tests cover bootstrap proofs, sessions, CSRF, re-authentication, provisioning, setup status and credential key lifecycle. A live browser session was not exercised manually; the manual browser steps below remain an operator check. Human Git review of the trust boundary and legacy-token transition is still required before archiving the change.

## First-boot proofs

First boot is the only unauthenticated administrative moment. When `admin_users` is empty:

- On a `127.0.0.1` listener, `POST /v1/bootstrap` creates exactly one administrator without a secret. The flow is disabled immediately after the first account exists; replay returns `409 administrator_exists`.
- On any other listener, the same request requires the one-time `bootstrapSecret`. Configure `AP_BOOTSTRAP_SECRET` or a private `0600` `AP_BOOTSTRAP_SECRET_FILE` (absolute path). On a fresh non-loopback start the control plane can generate the file in the private state directory and logs only its path. `GET /v1/bootstrap/status` reports whether setup is required and which proof is needed, never the secret.
- `AP_ADMIN_USER` with `AP_ADMIN_PASSWORD` provisions the first administrator at startup. If the user is supplied without a password, a high-entropy password is generated, printed once to standard output and marked for change at first sign-in. An existing administrator is never overwritten and later starts print no password.
- Interactive, environment and recovered administrators are recorded in `bootstrap_state` and `admin_audit`.

## Sessions and administrative authentication

Browser and console requests use the HTTP-only `ap_admin_session` cookie (`SameSite=Lax`, `Secure` over TLS or `X-Forwarded-Proto: https`, 12-hour expiry). State-changing requests must send the session-bound `X-CSRF-Token` header returned by sign-in and session status. Only hashes of the session and CSRF values are stored. Sensitive changes (credential-key generation/import, provider create/update, worker rotation/revocation) require password re-authentication within 15 minutes through `POST /v1/admin/reauth`. Signing out, account disabling, password changes and recovery revoke sessions.

The legacy `AP_ADMIN_TOKEN` bearer form remains only when explicitly configured as a fixture/transition path. Existing M1 fixtures use it; it is not required for the console or first boot. Automation credentials belong to scoped project-bot keys in later iteration `05-project-bot-credentials`.

## Ordered setup sequence

`GET /v1/setup-status` reads persisted PostgreSQL state and configuration and never trusts a client-side success message. Each step reports `complete`, `action_required`, `blocked`, `invalid` or `unavailable` plus prerequisites and the next eligible step. The order is:

1. Administrator account.
2. Database and migrations.
3. Credential-encryption key.
4. Model provider.
5. Enabled catalog model.
6. Registered project.
7. Project workload mapping.
8. Active worker.
9. Forgejo publication configuration.
10. Signed webhook ingress.

The console refuses actions whose prerequisite is incomplete and names the missing step. Existing domain APIs also reject dependent actions: provider creation needs the credential key, models need an existing provider, mappings need a project and an enabled model, and claims need an enabled mapping plus an available provider connection.

## Console secret handling and manual browser check

Open `http://127.0.0.1:8080/console` locally or through an approved TLS reverse proxy.

1. Create the first administrator (and paste the bootstrap secret on a non-loopback listener), or sign in. A generated password must be changed before any other action.
2. Confirm the checklist shows the next eligible step, generate the credential key on the control plane, and confirm the key value is never displayed.
3. Add a provider, add an enabled catalog model, register a project, save a workload mapping, create a project bot or project secret (if needed), and create a worker. Confirm list reads never show API keys, bot keys, Forgejo bot tokens, secret values, key material or worker tokens.
4. Reload the page. The session must restore only from the protected cookie; no credential is present in local/session storage, URLs or browser storage. Sign out and confirm the session no longer authorizes API reads.

The server-rendered HTML and scripts are static; the console keeps the CSRF token and password fields in memory only. A worker's pre-issued UUID/token and a project bot's API key are shown once in the DOM after creation or rotation and are not stored by the browser; the operator writes worker tokens to the worker's private `0600` token file and bot keys to the bot process's private configuration. Bot creation, rotation and revocation use the same session/CSRF and recent-password re-authentication model as other sensitive changes. The console can inspect bot metadata and recent audit actions without displaying the API key or Forgejo bot-user token. Provider keys, project secret values and encryption keys are never returned after submission. Secret create/rotate/revoke use the same session/CSRF and recent-password re-authentication model; the console lists secret metadata, role secret-reference status and grant history without values, and clears the write-only value field after each action.

## Credential inventory

| Purpose | Storage | Displayed | Replacement rule |
| --- | --- | --- | --- |
| Administrator password | Argon2id hash in `admin_users` | No | Change through authenticated flow or local recovery |
| Session secret | SHA-256 hash in `admin_sessions` | HTTP-only cookie only | Expire/revoke |
| CSRF token | Derived from session cookie; hash stored in `admin_sessions` | Authenticated session response/header only | New session |
| Bootstrap secret | Private file or runtime environment | Once to the operator path only | Disabled after first administrator |
| Credential-encryption key | Private `0600` file or runtime environment | Status only | Generate only when absent; import must decrypt every stored connection |
| Provider API key | AES-GCM ciphertext in PostgreSQL | No | Rotate through provider update |
| Forgejo service token | Private runtime file or environment | No | Replace file; restart verifier |
| Forgejo webhook secret | Runtime configuration | No | Must differ from authentication tokens |
| Worker UUID/token | UUID in PostgreSQL, SHA-256 token hash only | Token once at creation/rotation | Rotate/revoke |
| Project bot API key | SHA-256 hash in `bot_api_keys` | Once at creation/rotation | Rotate/revoke |
| Forgejo bot-user token | AES-GCM ciphertext in `bot_forgejo_credentials` | No | Replace through bot management; grant brokerage fails closed if undecryptable |
| Project secret version | AES-GCM ciphertext in `secret_versions` (local) or Vault KV v2 external reference | No | Rotate/revoke; approved attempts redeem short-lived one-time grants only |
| Vault backend token | Runtime environment or private `0600` file | No | Rotate runtime configuration; grants fail closed when unavailable/unauthorized |

Detectable credential-purpose collisions are rejected at configuration validation, administrator creation/change, provider creation/update and credential-key import. Responses, status endpoints and pages omit secret values; tests scan the admin, setup-status, provider, model, project, mapping, worker, key-status and console responses for every configured secret.

## Recovery paths

- **Locked-out administrator:** with database access, run `printf '%s\n' '<new-password>' | AP_DATABASE_URL=... control-plane recover-admin -username <name>`. The command requires an existing administrator, sets a new Argon2id password, clears disabled/forced-change state, revokes all sessions and writes an `admin.recover` audit record. It does not print the password or create a static token.
- **Forgotten credential-encryption key:** stored provider and ChatGPT connections are unrecoverable. If connections exist, generation is refused; import a candidate key and the control plane verifies it decrypts every stored connection before writing the key file. Otherwise reconnect providers. An existing private key file is never overwritten.
- **Lost worker token:** rotate through the console or `POST /v1/workers/{id}/rotate`, write the replacement once to the worker's private token file and restart the worker; the old token stops registering, polling state and claiming immediately. Revocation clears the hash and stops all worker requests.
- **Console unavailable remotely:** the API remains available; expose the console only through an approved TLS/session reverse proxy and verify `X-Forwarded-Proto: https` cookie behavior there.

## Skipped checks and limits

- Live browser automation and a live ChatGPT account were not run; the HTTP-level tests cover the console assets, session lifecycle and management flows.
- A live TLS reverse-proxy deployment was not tested. Cookie `Secure` behavior is verified on TLS requests in unit tests.
- External Forgejo/webhook live connectivity is represented by setup-status configuration checks only; the existing M1 Forgejo fixture remains the integration evidence.

## Task and spec issues

The console lists open task/spec issues returned by `GET /v1/issues?status=open` and shows them on task/job views. Capability mismatch issues name the role, model and missing capabilities; protected-path issues name the affected path and attempt evidence without credential values. Issues survive restart with stable IDs and are resolved through the authenticated API (`POST /v1/issues/{id}/resolve`); resolving records the actor, resolution and optional resulting revision.
