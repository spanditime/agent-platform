# Project bot credentials and Forgejo brokerage evidence

Status: implemented on branch `05-project-bot-credentials`, 2026-12-16. PostgreSQL tests cover bot creation, one-project binding, unknown scopes, unauthorized administration, key inspection/rotation/revocation/expiry, cross-project and missing-scope denial, grant binding, wrong-repository and expired-grant rejection, broker request/comment/review operations, human-authority preservation and redacted audit records. The end-to-end fixture verified real Forgejo 17.0.2 behavior. Human Git review of the bot trust boundary and Forgejo permissions is still required before archiving the change.

## Verified Forgejo 17.0.2 capabilities

Evidence was produced by `tests/fixtures/forgejo/bot-credentials.sh` and disposable scope probes against pinned Forgejo 17.0.2 on 2026-12-16:

- A non-admin user `project-bot` with repository `write` collaborator permission and a `write:repository,write:issue` access token pushed `bot/feature` through the control-plane short-lived Git grant, created draft pull request `#1` as `project-bot`, commented on it, and read pull/review/status metadata through the bot API.
- Scope separation observed on pinned Forgejo: `write:repository` supported Git push and draft PR creation but comments returned HTTP 403; `write:issue` supported comments but push and PR creation returned HTTP 403; the combined scope supported all broker actions.
- The bot user could not approve its own request (HTTP 422, self-approval rejected), could not merge before required approvals/checks (HTTP 405), and could not change or create branch protection (HTTP 403, requires repository admin). The control-plane approval endpoint rejected the bot key (HTTP 401), and the bot's comment claiming `APPROVED` created no approval record and no Forgejo `APPROVED` review.
- Revoking the control-plane bot key immediately rejected later broker use with HTTP 401. Control-plane logs, API responses and `bot_audit` contained none of the bot API key, Forgejo bot token or Git grant token.

The implementation and remaining boundary limits are recorded in [ADR 0007](../decisions/0007-project-bot-credential-boundary.md). In particular, Forgejo repository-write collaborators can review other users' requests, so the platform does not expose any review/approval/merge/protection broker action and continues to require control-plane human approval evidence plus protected-branch and CI gates. Bot comments are not trusted as human approval and are not distinguished by a cryptographic marker.

## Credential handling

- `project_bots` stores bot identity, owning project, dedicated Forgejo username, branch pattern, state and last-used timestamp. It never stores the bot API key or Forgejo token.
- `bot_api_keys` stores only a SHA-256 key hash, explicit scopes, expiry, revocation and rotation links. The API key is returned once at creation or rotation.
- `bot_forgejo_credentials` stores the long-lived Forgejo bot token encrypted with the control-plane credential key using AES-GCM and bot-specific associated data. Admin reads never return it.
- `bot_git_grants` stores only a hash of the short-lived Git grant token plus bot, key, project, repository, exact branch, branch pattern and expiry. Grants are invalidated by key rotation/revocation and bot revocation.
- `bot_audit` records allowed and denied authentication/project/scope checks and privileged broker actions, including failures, with stable bot/project/action/target/time/outcome fields and no secret values. Denials for unknown bearer credentials have null bot/project references.

## Operator notes

Create a dedicated non-admin Forgejo user, grant repository collaborator write permission, generate a scoped access token with `write:repository,write:issue`, and create the control-plane bot with that username/token and chosen scopes/branch pattern from the admin console or `POST /v1/bots`. The key is shown once; store it in the bot process's private configuration. Rotate through the console or API when lost and revoke immediately when compromised. Configure the project repository with protection requiring independent CI and human approval; bot-created draft requests remain subject to those gates.
