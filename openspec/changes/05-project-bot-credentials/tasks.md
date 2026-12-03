# Tasks

## 1. Bot identity and key storage

- [ ] 1.1 Add `project_bots`, `bot_api_keys` and `bot_audit` with forward-compatible migrations. Store only key hashes, enforce one project per bot and validate scopes. Add PostgreSQL tests for creation, cross-project use and unknown scopes; update `docs/architecture/domain-and-persistence.md` and `changelog.md`.
- [ ] 1.2 Add administrator create, inspect, rotate and revoke operations. Return a key only at creation or rotation and never in later reads. Add tests for unauthorized operations and immediate revocation.
- [ ] 1.3 Add bot authentication middleware and scope checks to the relevant API routes. Ensure a bot key cannot reach administrator, approval or merge operations. Add negative authorization tests.

## 2. Credential brokerage and actions

- [ ] 2.1 Associate a bot with a dedicated Forgejo bot user and store its long-lived credential outside the bot record. Add a broker endpoint for `request:create`, `branch:push`, `comment:write` and `review:read` grants.
- [ ] 2.2 Verify Forgejo bot-user token scopes for creating draft requests, pushing authorized feature branches and commenting, and verify the identity cannot approve, merge or change branch protection. Record versioned evidence in `docs/knowledge/`.
- [ ] 2.3 Bind grants to bot, project, repository, branch pattern and expiry. Test wrong repository, wrong project, expired grant and revoked key. Redact the Forgejo token from responses, logs and results.

## 3. Console and audit

- [ ] 3.1 Add bot management to the admin console: create, metadata view, rotation, revocation and recent actions. Display the key only once and integrate with the session/CSRF model.
- [ ] 3.2 Record audit events for bot authentication and privileged actions, including denied attempts. Ensure audit records do not contain key material.

## 4. Verification and handoff

- [ ] 4.1 Add an end-to-end fixture where a bot creates a draft request, pushes a feature branch and comments; verify it cannot approve or merge.
- [ ] 4.2 Run `task validate:fast`, `task validate:postgres` and the Forgejo fixture; update `changelog.md` with actual results and material limitations.

## Workflow follow-up

- Obtain human Git review of the bot trust boundary, Forgejo scopes and one-project-per-bot model before implementation.
- After implementation, independent validation and human review, sync accepted behavior and archive this change with its changelog.
