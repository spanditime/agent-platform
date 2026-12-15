# project-bot-credentials Specification

## Purpose

Give each project a dedicated automation identity that can create requests, push branches and comment under its own name, using scoped API keys and short-lived repository grants instead of shared administrator or long-lived Forgejo credentials.

## Requirements

### Requirement: REQ-BOT-001 Project-scoped bot identity and API key
The control plane SHALL let an authorized administrator create a bot identity associated with exactly one project and issue a project-scoped API key. The key SHALL be shown once, stored only as a hash, and carry explicit action scopes. [Source: user request for bot API keys associated with projects; `docs/governance/policy.yaml` GOV-013; newly proposed.]

#### Scenario: Create a project bot
- **WHEN** an administrator creates a bot for a project with valid scopes
- **THEN** the control plane returns the API key once and records the bot, project and scopes without the key

#### Scenario: Inspect a bot
- **WHEN** an administrator retrieves the bot later
- **THEN** the response shows project, scopes, state and last-used metadata without the key

#### Scenario: Cross-project key use
- **WHEN** a bot key for one project calls an endpoint for another project
- **THEN** the control plane rejects the request without changing either project

### Requirement: REQ-BOT-002 Scoped bot authorization
A bot API key SHALL authorize only the scopes granted to it. The initial scopes SHALL distinguish request creation, feature-branch push, comment writing and review reading. A bot SHALL NOT receive administrator, approval or merge scope. [Source: user request that bots create requests, push and comment; accepted `integration-gates` requirements; newly proposed.]

#### Scenario: Create a request
- **WHEN** a bot with `request:create` submits a valid change request for its project
- **THEN** the control plane records the request under the bot identity

#### Scenario: Push a branch
- **WHEN** a bot with `branch:push` requests a Git grant for an authorized feature branch
- **THEN** the control plane issues a short-lived grant limited to that branch and attempt

#### Scenario: Attempt approval or merge
- **WHEN** a bot attempts to approve, merge or change branch protection
- **THEN** the control plane rejects the action regardless of its other scopes

#### Scenario: Missing scope
- **WHEN** a bot calls an action outside its granted scopes
- **THEN** the control plane rejects the request without performing the action

### Requirement: REQ-BOT-003 Dedicated bot user credential brokerage
Each project bot SHALL act through a dedicated Forgejo bot user. The long-lived bot-user credential SHALL remain in control-plane secret storage and SHALL NOT be delivered to the bot. The control plane SHALL broker short-lived Git and API grants scoped to the bot, project and action. [Source: user request for special bot user credentials; `docs/architecture/execution-and-integration.md`; newly proposed.]

#### Scenario: Broker a push grant
- **WHEN** an authorized bot requests a Git grant for its project
- **THEN** the control plane authenticates the bot key and forwards the operation under the bot user without exposing the long-lived token

#### Scenario: Wrong repository
- **WHEN** a bot requests a grant for a repository outside its project
- **THEN** the control plane rejects the request and records an audit event

#### Scenario: Long-lived credential leakage
- **WHEN** a bot response, log or attempt result is inspected
- **THEN** the Forgejo bot-user token does not appear

### Requirement: REQ-BOT-004 Rotation, revocation and audit
The control plane SHALL support rotating and revoking bot keys, SHALL stop authorizing a revoked or rotated key immediately, and SHALL record an audit event for bot authentication and privileged actions. [Source: `docs/governance/policy.yaml` GOV-013; newly proposed.]

#### Scenario: Rotate a key
- **WHEN** an administrator rotates a bot key
- **THEN** the old key stops authorizing and the replacement is shown once

#### Scenario: Revoke a key
- **WHEN** an administrator revokes a bot key
- **THEN** the bot cannot create requests, push, comment or read reviews

#### Scenario: Audit a bot action
- **WHEN** a bot creates a request or push grant
- **THEN** the audit record identifies the bot, project, action, target and time without the key

### Requirement: REQ-BOT-005 Bot management console
The admin console SHALL let an administrator create, inspect, rotate and revoke project bots and see recent actions. It SHALL NOT display a key after the creation or rotation response. [Source: user request for project/model management UI; newly proposed.]

#### Scenario: Create bot in console
- **WHEN** an administrator creates a bot with project and scopes
- **THEN** the console displays the key once and then shows only metadata

#### Scenario: Revoke bot in console
- **WHEN** an administrator revokes a bot
- **THEN** the console shows the revoked state and later actions fail

### Requirement: REQ-BOT-006 Human authority preserved
A bot SHALL NOT supply human approval or merge evidence, and the control plane SHALL continue to require a human decision for the exact reviewed revision. [Source: `docs/governance/policy.yaml` GOV-004/GOV-005/GOV-012; accepted `integration-gates` requirements; newly proposed.]

#### Scenario: Bot posts an approval
- **WHEN** a bot comment or API call claims approval
- **THEN** the control plane does not treat it as human approval

#### Scenario: Bot opens a request
- **WHEN** a bot creates a draft request
- **THEN** the request still requires independent CI and human review before merge
