# Implementation changelog

Records completed work on this change. Planned work remains in `tasks.md`.

## 2026-12-16 — Project bot credentials and Forgejo brokerage

- Added migration `000008_project_bot_credentials` (28 application tables total): `project_bots` with single-project ownership, dedicated Forgejo user, state, branch pattern and timestamps; `bot_forgejo_credentials` storing the AES-GCM-encrypted long-lived Forgejo token outside the bot record; `bot_api_keys` storing only SHA-256 key hashes, explicit validated scopes, expiry/revocation/rotation lineage; hashed short-lived `bot_git_grants` bound to bot/key/project/repository/exact branch/branch pattern/expiry; and `bot_audit` for allowed/denied authentication and actions without key material.
- Added domain scope and branch-pattern validation (`internal/domain/projectbot`) with fixed scopes `request:create`, `branch:push`, `comment:write`, `review:read`; administrator, approval, merge, policy and worker scopes are rejected, and only trailing-`*` feature branch patterns are accepted.
- Added administrator bot create/list/inspect/rotate/revoke/audit APIs, console management UI, one-time API key display, recent-action view and recent-password/CSRF integration. Bot API keys and Forgejo tokens are never returned by later reads; revoking/rotating invalidates keys and outstanding grants immediately.
- Added bot bearer middleware and scoped project broker routes for draft request creation, short-lived receive-pack Git grants, comments and review/status reads, plus `/v1/bot-git/{grant}/{path...}` Git smart HTTP brokerage restricted to the exact granted branch. Bot keys cannot access administrative, approval, publication, integration or worker routes; bot comments/keys create no human approval records.
- Added Forgejo adapter support for issue/PR comments and reviewer metadata. Added `bot-credentials.sh` end-to-end fixture to Taskfile `validate:integration`, verifying pinned Forgejo 17.0.2 non-admin bot push/draft PR/comment/review-read behavior, rejection of self-approval, merge without human authority and branch-protection changes, immediate revocation and secret redaction.
- Added PostgreSQL integration tests covering bot creation, unknown scopes, unauthorized admin calls, cross-project and missing-scope denial, key inspection without secrets, wrong-repository/expired-grant rejection, rotation/revocation/expiry, broker request/comment/review boundary, human-authority preservation and redacted audit records.
- Added versioned evidence in `docs/knowledge/project-bot-credentials.md` and [ADR 0007](../../../../docs/decisions/0007-project-bot-credential-boundary.md); updated OpenAPI, API/domain persistence docs, console knowledge note and decision indexes.

Merge reconciliation (2026-12-16):

- Merged `main` after `04-project-agent-policy` was accepted, resolving conflicts so bot management, task/spec issues, OpenAPI routes, docs and migration validation are all retained.
- Renumbered the bot schema migration from `000007_project_bot_credentials` to `000008_project_bot_credentials` after `000007_project_agent_policy` was merged into `main`; migration validation now expects 28 application tables.

Validation actually run on 2026-12-16:

- `nix develop -c task validate:fast` — passed (project, specs, contracts, architecture, Go tests/vet).
- `nix develop -c bash scripts/validate-migrations.sh` — passed (28 tables).
- `nix develop -c task validate:postgres` — passed, including new `TestPostgresProjectBotLifecycleAndAuthorization` and `TestPostgresProjectBotBrokerBoundary`.
- `nix develop -c task validate:integration` — passed, including worker/OpenCode/DeepSeek fixtures, pinned Forgejo 17.0.2 API fixture, M1 runner fixture and new `tests/fixtures/forgejo/bot-credentials.sh`.
- `git diff --check` — passed.

Material limitations and handoff:

- The long-lived Forgejo bot token is stored in encrypted control-plane storage (`bot_forgejo_credentials`) using the existing credential-encryption key rather than a separate external secret broker; external secret-broker abstraction remains iteration `06-secret-broker` scope.
- Configuration: a bot is created with its encrypted Forgejo token; there is no separate token-rotation endpoint yet (replace/recreate the bot credential is follow-on work), and one active API key per bot is supported through rotation.
- Forgejo 17.0.2 repository-write collaborators can submit official reviews on other users' requests; the broker exposes no review/approval/merge/protection action and human approval still requires control-plane `api-human` approval evidence plus protected-branch/CI gates. Bot comments are not cryptographically marked and are never treated as approval.
- The live fixture uses loopback Forgejo and a non-admin collaborator; production deployment/token-scope topology remains human-reviewed operational configuration.
- Human Git review of the bot trust boundary, Forgejo scopes and one-bot-per-project model, independent validation and OpenSpec spec sync/archive remain required.

## 2026-12-16 — Archived after human Git merge

- Merged into `main` (PR #8) and synced `project-bot-credentials` requirements into `openspec/specs/`. Archived as `openspec/changes/archive/2026-12-16-05-project-bot-credentials/`.
