# Proposal

## Why

Early feature work and spec generation are still hard to do manually with the same sandbox and connection setup the platform uses. Operator tooling needs a small project-scoped CLI that connects to the deployed agent-platform server, obtains separately configured manual-development credentials and creates interactive sandboxes matching worker attempts, so the platform path can be reproduced and exercised before and alongside automated agents.

## What Changes

- Add a small `agent-platform`/`ap` CLI for project sandbox management that connects to the deployed control-plane server and supports interactive manual-development sessions.
- Add administrator-managed, project-scoped manual-development API credentials, configured separately from administrator, project-bot and worker credentials, with rotation, revocation and audit.
- Let an administrator choose whether manual development uses the project's existing worker inference/Git connections or separately configured connections, brokered by the control plane without exposing long-lived secrets.
- Add server-side creation and persistence of manual agent sessions (operator identity, project, revision, role/model, sandbox profile, sandbox identity, state, timestamps and redacted events), including resume/list/inspect/terminate and cleanup.
- Create operator sandboxes with the project's declared sandbox profile (image, writable allowlist, resource limits, read-only runtime and egress) in interactive mode: skip automated task-scope, protected-path and pre-commit enforcement for operator ease, but keep sandbox confinement, fail-closed backend checks, project scoping and no stable-branch merge authority.
- Verify the CLI and server session persistence with the agent inside the sandbox-in-sandbox deployment from `06e-sbx-in-sbx-test-deployment`.

This is a new M3 tooling capability delivered before dogfooding so manual development and spec generation can use the same deployed platform and sandbox contract. It adds externally visible API and CLI behavior, so it creates a new `manual-sandbox-cli` capability.

## Capabilities

### New Capabilities

- `manual-sandbox-cli`: project-scoped manual-development credentials, interactive operator sandbox sessions, connection selection and persisted server-side manual agent session records.

### Modified Capabilities

None.

## Impact

Affected areas are the Go control plane (new migration, admin API/console metadata, credential/connection brokerage, session persistence), a new CLI executable under `cmd/`, project sandbox-profile resolution shared with the worker, contracts/docs/tests and the `06e` deployment harness. The CLI is for manual development/spec generation only: it SHALL NOT supply human approval or merge evidence, mutate stable branches, or satisfy automated task attempts or fencing tokens. Human review is required for the credential/session boundary and any roadmap update.
