# Proposal

## Why

Automation currently has no project-scoped identity. An operator either uses the shared administrator token or a long-lived Forgejo token, so actions cannot be attributed to a project or limited to the actions a bot needs. A bot must be able to create change requests, push a branch and comment on requests under a dedicated project identity without gaining human approval or merge authority.

## What Changes

- Add project bot identities with project-scoped API keys. An API key is shown once, stored as a hash, and limited to explicit scopes such as `request:create`, `branch:push`, `comment:write` and `review:read`.
- Associate each bot with one project and a dedicated Forgejo bot user. The long-lived Forgejo bot credential stays in control-plane secret storage; the bot receives only an attempt- or action-scoped grant.
- Let the bot create draft change requests, push authorized feature branches and comment on requests and issues. It SHALL NOT approve, merge, change branch protection or perform administrator actions.
- Add rotation, revocation, last-used metadata and an audit trail for bot actions. A revoked key cannot create requests, push or comment.
- Add bot management to the admin console: create, inspect, rotate, revoke and view recent actions without revealing the key after creation.
- Keep bot credentials distinct from administrator sessions, worker tokens, provider keys and the Forgejo service token.

This proposal is planning only. The current path uses administrator and Forgejo service credentials directly; project bot identities and scoped API keys are newly proposed.

## Capabilities

### New Capabilities

- `project-bot-credentials`: project-scoped bot identities, API keys, credential brokerage and restricted request/push/comment actions.

### Modified Capabilities

None. Existing integration gates remain authoritative and continue to reject bot-supplied approval or CI claims.

## Impact

Affected areas are project registry, authentication middleware, Forgejo adapter, secret storage, audit, admin console, API contract and tests. It requires human Git review because it introduces a new automation identity and delegates repository actions. Source targets: `docs/product/roadmap.yaml` M2, `docs/architecture/api.md`, `docs/architecture/execution-and-integration.md`, `docs/governance/policy.yaml` GOV-012/GOV-013, and the accepted `integration-gates` spec.
