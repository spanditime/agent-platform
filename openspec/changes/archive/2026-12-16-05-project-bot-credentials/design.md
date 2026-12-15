# Design

## Context

The control plane currently authorizes administrators with a shared token and uses a dedicated Forgejo service user for publication. Workers receive attempt-scoped Git grants. There is no project-scoped automation identity, so a bot cannot be attributed or limited to request/push/comment actions.

## Trust boundary

- The administrator session creates and revokes bots.
- A bot API key authenticates one bot identity tied to one project and a fixed scope set.
- The bot never holds the long-lived Forgejo bot-user credential. The control plane brokers Git and API grants.
- The bot cannot approve, merge, change branch protection or perform administrative actions.
- Human approval remains separate and cannot be supplied by a bot key or comment.

## Data model

- `project_bots`: id, project_id, forgejo_user_ref, state, created_at, last_used_at.
- `bot_api_keys`: id, bot_id, key_hash, scopes, created_at, expires_at, revoked_at, rotated_from.
- `bot_audit`: bot_id, project_id, action, target, revision, timestamp, outcome.
- Secret store reference for the Forgejo bot-user token, outside `project_bots`.

Keys are random 32-byte values encoded for one-time display. Only a hash is stored. Scopes are explicit strings; unknown scopes are rejected.

## Authorization model

Initial scopes:

| Scope | Allows |
| --- | --- |
| `request:create` | Create draft change requests for the bot's project |
| `branch:push` | Obtain a short-lived Git grant for an authorized feature branch |
| `comment:write` | Comment on requests and issues in the project |
| `review:read` | Read request, review and CI metadata |

Explicitly absent: `approval:*`, `merge:*`, `admin:*`, `policy:*`, `worker:*`.

## Credential brokerage

The bot calls a control-plane endpoint with its API key. The control plane resolves the bot, project, scope and target, then either performs the Forgejo action or issues a short-lived Git grant. The Grant is bound to the bot, project, repository, branch pattern and expiry. The long-lived Forgejo credential is loaded from private runtime configuration or the secret broker and is never returned.

## Audit and recovery

- Every authentication and privileged action creates an audit event, including denied attempts.
- Rotation invalidates the old key at the next request; revocation is immediate.
- A lost bot key is replaced by rotation; the old key cannot be recovered.
- If the Forgejo bot token is rotated, new grants fail closed until the control plane runtime secret is replaced and verified.
- If a bot is deleted, its audit records remain.

## Open research

- Decide whether bots are global identities or per-project service accounts. The proposal uses one project per bot for isolation.
- Verify Forgejo token scopes for a non-admin bot user that can create PRs, push branches and comment but cannot approve or merge.
- Decide whether bot comments are distinguished from human comments by a marker and whether the marker is trustworthy.
- Record the credential-broker design and Forgejo capability evidence in an ADR.

## Alternatives considered

- Reuse the administrator token: rejected because it cannot be scoped or attributed.
- Give each bot the Forgejo token: rejected because it exposes a long-lived credential and bypasses control-plane policy.
- Use a single shared bot for all projects: rejected because one project could act on another.
