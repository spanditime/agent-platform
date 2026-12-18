# Design

## Context

`11-docker-sandbox-execution` and `13-agent-session-execution` define worker-owned sandboxes and sessions. `05-project-bot-credentials` defines hashed project bot keys and short-lived grants, and `06-secret-broker` defines one-time secret grants with redaction. Operators still lack a way to launch an interactive sandbox that mirrors a worker attempt and uses the deployed control plane's project configuration. This iteration adds that tooling as a new M3 capability delivered early, after `06e` proves the deployed sandbox-in-sandbox stack and before `07` dogfooding.

## Components

- **CLI (`cmd/agent-platform` or `cmd/ap`)**: small Go command-line client. Configuration is loaded from a private operator config file/environment (`AP_SERVER_URL`, project ID, manual-development credential file) and never prints credentials. Commands follow a simple session-oriented grammar (for example `manual create`, `manual ls`, `manual inspect`, `manual resume`, `manual exec`/`attach`, `manual stop`). It uses the local `sbx` CLI and host-daemon endpoint (`SBX_DAEMON`) to create/manage the interactive sandbox, and talks to the control plane for credentials, grants, profile resolution and session persistence.
- **Control plane manual-development API**: admin endpoints to create/rotate/revoke project-scoped manual-development credentials and select connection reuse vs separate manual connections. Session endpoints authenticate the manual credential, validate project/revision/profile, issue short-lived inference/Git grants, persist session state and return redacted session/sandbox metadata. Admin console exposes metadata, audit and connection selection only, never secret values or credential material after creation.
- **Persistence**: a new migration adds manual-development credential hashes, project connection-selection/policy records, and manual agent sessions/events (or reuses existing audit/session stores where appropriate). Manual sessions are explicitly distinguished from `jobs`, `attempts`, leases and approvals so they cannot satisfy automated gates.
- **Shared sandbox-profile resolution**: reuse the existing project sandbox-profile parsing/preflight logic rather than duplicating a second profile model. Interactive mode toggles only the automated task-scope/protected-path/pre-commit checks; confinement, fail-closed backend checks, image, mounts, read-only runtime, resource limits and egress remain enforced.

## Interaction flow

1. Operator configures the CLI with the deployed control-plane URL, project ID and private manual-development credential file.
2. CLI calls the control plane to create a manual session for an exact project revision, role/model and optional title; the server validates authorization/project/model and persists a `manual_session` record.
3. Server returns the resolved profile revision and short-lived/session-scoped connection grants or brokered endpoints, never long-lived secrets.
4. CLI launches the local/interactive `sbx` sandbox with the resolved profile and the session runner environment; it may skip worker task-scope/protected-path/pre-commit gates but must keep sandbox confinement and preflight checks.
5. CLI records state transitions/events (redacted) through the session API; operator can detach/resume by session ID and terminate to trigger bounded sandbox cleanup.
6. The session record, grants and audit remain queryable after CLI exit; termination marks the session terminated and reports cleanup.

## Connection brokerage

- Administrators choose per project whether manual sessions reuse the worker's project inference/Git connection configuration or use separate manual-development connections.
- For reuse, the control plane resolves the same provider/model/Forgejo endpoints and issues short-lived manual-session-scoped grants; worker credentials and task grants remain unaffected.
- For separate connections, admin-configured manual provider/Forgejo credentials remain encrypted in control-plane storage/secret backend and are only brokered as short-lived grants.
- Git grants for manual sessions are feature-branch scoped and cannot target the stable branch; no approval/merge scope exists.

## Security and boundaries

- Manual-development credential is project-scoped, hashed, rotatable/revocable, audited, and distinct from admin, bot and worker credentials.
- Interactive mode relaxes only automated policy gates that would block exploration/spec generation; it does not disable sandbox confinement, default-deny egress, read-only runtime or resource limits.
- Manual session results/events are non-task evidence: they cannot mark tasks delivered, supply fencing tokens or satisfy human approval/integration gates.
- Same redaction rules as worker results/logs/audit apply; no credential values in DOM/CLI output/logs.

## Open research

- Exact CLI command names and whether attach is a subprocess `sbx exec`/interactive shell or `sbx run` wrapper.
- Minimal session event schema needed for manual sessions without duplicating the full worker attempt event stream.
- Whether manual sandboxes are created on the operator host only or may request a worker-hosted session later; start with operator-local `sbx` for parity and keep server persistence authoritative.
- How the CLI obtains the project sandbox profile at an exact revision when the repository is reachable only through the control plane's Git broker (resolve server-side and return profile revision/metadata).
