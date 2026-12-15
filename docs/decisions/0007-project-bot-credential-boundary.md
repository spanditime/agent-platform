# ADR 0007: Project bot credential boundary

Status: implemented in iteration `05-project-bot-credentials`, merged and archived as `openspec/changes/archive/2026-12-16-05-project-bot-credentials/` on 2026-12-16.

## Context

Automation needed a project-scoped identity for creating draft change requests, pushing authorized feature branches, commenting and reading review metadata without sharing administrator or long-lived Forgejo credentials. The control plane already owns provider and worker credentials and brokers attempt-scoped Git access through loopback routes.

## Decision

- Each bot belongs to exactly one project and has one dedicated non-admin Forgejo user. The long-lived Forgejo bot token is AES-GCM encrypted in `bot_forgejo_credentials` with the control-plane credential key and domain-separated associated data; it is never stored in `project_bots`, returned by an API or written to audit/log output.
- Bot API keys are 32-byte random values returned only once at creation or rotation. Only their SHA-256 hash is stored in `bot_api_keys`; keys carry explicit scopes from the fixed vocabulary `request:create`, `branch:push`, `comment:write`, `review:read`. Administrator, approval, merge, policy and worker scopes do not exist.
- The broker exposes only the four scoped actions and a short-lived loopback Git smart HTTP route using a grant bound to bot, key, project, repository, exact branch, branch pattern and expiry (default 300 seconds, maximum 900). Revoking or rotating a key invalidates its outstanding grants immediately.
- The control plane's administrator, approval, publication and integration routes remain session/legacy-admin authenticated and reject bot bearer keys. Bot comments are never treated as human approval. Human approval continues to require the control-plane approval record with `source: api-human` for the reviewed revision, alongside external CI and Forgejo observation.
- Authentication and privileged actions, including denials, are appended to `bot_audit` without key or token material. Bot management operations are also recorded in `admin_audit` and require recent administrator authentication for creation, rotation and revocation.

## Evidence

Pinned Forgejo 17.0.2 and the disposable [bot fixture](../../tests/fixtures/forgejo/bot-credentials.sh) verified on 2026-12-16:

- A non-admin Forgejo user with repository `write` collaboration and a token scoped `write:repository,write:issue` can push a feature branch through the control-plane Git broker, create a draft pull request as the bot user, comment on it and read review/status metadata.
- Scope probing on the same pinned version observed `write:repository` alone allowed push and PR creation but rejected comments with HTTP 403; `write:issue` alone allowed comments but rejected push and PR creation; the combined scope allowed all required broker operations.
- The bot user's attempt to approve its own request was rejected with HTTP 422 (`approve your own pull is not allowed`), merging with unmet protection returned HTTP 405, and changing or creating branch protection returned HTTP 403. Revoking the control-plane bot key returned 401 on subsequent broker use.
- The fixture scanned control-plane logs, API responses and `bot_audit` for the bot API key, Forgejo bot token and Git grant token with no matches.

## Consequences and limits

Forgejo 17.0.2 repository-write collaborators can submit an official review on another user's request; token scopes do not separate review submission from comment/request writes. The platform boundary relies on never exposing a review/approval/merge/protection broker action, keeping the long-lived Forgejo token inside the control plane, requiring protected branches with human review and independent CI, and requiring control-plane human approval records for delivery. Bot-authored comments are not distinguished by a cryptographic marker; they are simply never accepted as approval evidence. A leaked control-plane bot token would be equivalent to the configured Forgejo collaborator permissions and would need immediate rotation, which is why the token is encrypted and never delivered to the bot.

## Alternatives considered

- Shared administrator token: rejected because it is not project-scoped or attributable.
- Delivering the Forgejo bot token to the bot process: rejected because it exposes a long-lived credential and bypasses broker policy.
- One shared bot across projects: rejected because a project could act on another.
