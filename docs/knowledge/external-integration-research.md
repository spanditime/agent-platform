# External integration research

Status: M0/M1 disposable interfaces verified for the fixture profile. Production runner isolation, external model credentials and deployed n8n workflows remain unverified.

Research targets: Forgejo draft PRs, reviews, checks and protection; Actions Runner isolation; project-supplied OpenCode CLI/events/cancellation/auth; OpenSpec layout and CLI; optional n8n webhook/auth contracts. Record tested versions, date, reproducible commands or fixtures, observed responses and uncertainty before writing an adapter. See the [archived M0 tasks](../../openspec/changes/archive/2026-12-03-bootstrap-control-plane/tasks.md).

## Verified: OpenSpec initialization

- Date: 2026-12-03.
- Source: OpenSpec flake input pinned in `flake.lock`.
- Command: `nix develop . --command openspec --version`; observed `2.3.0`.
- Command: `nix develop path:/tmp/agent-platform-flake --command openspec init --scope project --tools codex`, using a temporary copy of the same locked flake while `flake.nix` was untracked; observed seven generated skills in `.agents/skills/`, preserving the existing `openspec/config.yaml`.
- Command: `nix develop . --command openspec validate --changes`; observed one passing change, `bootstrap-control-plane`.
- Command: `nix develop . --command openspec list --specs`; observed no accepted specs.

This verifies the local CLI workflow, not Forgejo, n8n, OpenCode or runner interfaces.

## Verified: project-supplied OpenCode CLI subset

- Date: 2026-12-03. The [managed-project flake](../../templates/managed-project/flake.nix) and lock supply OpenCode 2.4.1; the platform flake does not package it.
- `nix develop path:./templates/managed-project --command opencode --version` returned `opencode v2.4.1`.
- `opencode run --help` in that shell exposed `--standalone`, `--format json`, `--model`, `--agent`, `--session` and `--archived`. The [official CLI documentation](https://opencode.ai/docs/cli/commands/) describes newline-delimited JSON output and provider authentication.
- With an isolated temporary home and invalid model `invalid/none`, `opencode run --standalone --format json --model invalid/none` returned exit 1 and one JSON error event with `type: error`, `sessionID` and `error.type: provider.no-route`. No real model credentials or paid provider were used.
- `opencode auth --help` exposed `list`, `login`, `logout`, `export`, `import` and `switch`; `export` was not run because it can emit secrets.
- The [local cancellation fixture](../../tests/fixtures/opencode/m0-cancel.sh) routed a project-flake OpenCode session to a nonresponding loopback OpenAI-compatible mock. It observed `POST /v1/chat/completions`; SIGTERM caused OpenCode to exit 143 within the fixture deadline. This verifies basic process termination while an inference request is active. The M0 capability probe still reports `CancellationVerified: false` because the future worker has not implemented bounded process-tree cleanup, escalation or restart recovery.

## Verified: disposable Forgejo API subset

- Date: 2026-12-03. Forgejo 17.0.2 and Runner 13.2.2 came from the pinned nixpkgs revision in `flake.lock`. The reproducible [API fixture](../../tests/fixtures/forgejo/m0-api.sh) uses loopback, a temporary SQLite database and generated disposable credentials; it cleans up without changing an installation.
- The fixture created a repository, feature branches, a protected `main` rule with one required approval and `ci/test` status context, and three PRs. `WIP:` in the first title yielded `draft: true`; its merge POST returned HTTP 405 with a work-in-progress reason. A normal PR without the status returned HTTP 405 for missing required checks; another with a passing check but no approval returned HTTP 405 for insufficient approvals. Review POST returned HTTP 200; status POST returned HTTP 201. No branch was merged.
- Forgejo's [API guide](https://forgejo.org/docs/latest/user/api/usage/) identifies the per-instance OpenAPI document at `/swagger.v1.json`; the fixture inspected its PR, review, status and branch-protection paths and body definitions. API compatibility is major-version scoped, so adapters must verify the installed major version.
- Runner 13.2.2 `generate-config` exposed host and container labels, `container.privileged: false`, and `container.docker_host: "-"`. The official [security guidance](https://forgejo.org/docs/latest/admin/actions/security/) says host runners provide no real isolation. This is configuration research, not a successful independent CI run.
- M1 follow-up: the [disposable delivery fixture](../../tests/fixtures/forgejo/m1-runner.sh) observed a real Actions check, exact-head review, protected human merge and control-plane reconciliation under Forgejo 17.0.2 and Runner 13.2.2. The fixture used a trusted `host` runner label because container daemon access was unavailable; it does not verify production isolation. See [ADR 0002](../decisions/0002-forgejo-merge-and-runner-gates.md).

## Verified: M1 project-flake OpenCode execution

- Date: 2026-12-03. The [local mock fixture](../../tests/fixtures/opencode/m1-mock-success.sh) exercised OpenCode 2.4.1 via the managed-project flake with a streaming OpenAI-compatible provider stub. OpenCode invoked its `write` tool, wrote `agent-result.txt`, emitted JSON events and exited 0.
- The [end-to-end Forgejo fixture](../../tests/fixtures/forgejo/m1-runner.sh) ran the same model stub through the Go worker, recorded baseline, OpenCode version, output and exit status, pushed only the fixture result branch, and delivered after the real Actions status and reviewer merge were observed. No paid model or external credential was used.
- The [PostgreSQL fixture](../../scripts/test-postgres.sh) verified concurrent duplicate claims, stale/expired completions, duplicate signed Forgejo deliveries and unauthorized merged PR rejection. Native Actions statuses have a null `creator` and an internal Actions job target; the latest status ID must be used because the status endpoint returns history, including pending records.

## Verified: n8n node/event interface subset

- Date: 2026-12-03. Pinned nixpkgs supplies n8n 2.39.6. `n8n export:nodes --output=...` in an isolated `N8N_USER_FOLDER` exported 915 node descriptors; no installation workflow was started.
- The exported Webhook node (`n8n-nodes-base.webhook`, default version 2.1) supports POST, `authentication: headerAuth` and `responseMode: onReceived`. The HTTP Request node (`n8n-nodes-base.httpRequest`, default version 4.5) supports POST and generic credential authentication. Telegram Trigger (`n8n-nodes-base.telegramTrigger`, default version 1.5) supports `message` and `callback_query` updates. These match the [Webhook](https://docs.n8n.io/integrations/builtin/core-nodes/n8n-nodes-base.webhook/), [HTTP Request](https://docs.n8n.io/integrations/builtin/core-nodes/n8n-nodes-base.httprequest/) and [Telegram Trigger](https://docs.n8n.io/integrations/builtin/trigger-nodes/n8n-nodes-base.telegramtrigger/) documentation.
- Proposed normalized payload examples are in `tests/fixtures/n8n/`; both pass `check-jsonschema --schemafile contracts/event/normalized.schema.json`. The event envelope carries `source`, `eventId`, `kind`, `occurredAt` and `payload`. Telegram actor references are claims requiring control-plane provenance checks, not approval evidence by themselves.
- Proposed authentication flow: n8n receives a webhook through header authentication or Telegram credentials, then sends a normalized request to the control-plane API using a separate integration credential stored in n8n. The control plane authenticates, deduplicates by source/event ID, and retains authority over approvals and integration. Forgejo's [webhook documentation](https://forgejo.org/docs/v17.0/user/repository/webhooks/) identifies `X-Forgejo-Delivery` and `X-Forgejo-Signature`; the latter must be verified against raw body before relying on forwarded event content.
- No production n8n workflow or credential was created. Actual Telegram and Forgejo delivery, raw signature verification through n8n, and the control-plane ingress contract remain M2 work. n8n is optional for M1.
