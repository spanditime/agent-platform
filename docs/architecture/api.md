# API contract (M1 HTTP JSON /v1)

The implemented M1 routes are described in [OpenAPI](../../contracts/openapi.yaml). Project registration, bootstrap submission, model settings, worker creation and approval management authenticate with an administrator session cookie plus `X-CSRF-Token` on state-changing requests. The legacy `AP_ADMIN_TOKEN` bearer form is accepted only when explicitly configured as a fixture/transition path. Claims and attempt updates use the enrolled worker's own token. Direct Forgejo webhook ingress uses `X-Forgejo-Delivery` and an HMAC-SHA256 `X-Forgejo-Signature` with `AP_FORGEJO_WEBHOOK_SECRET`. Signed webhook payloads enter the inbox and never directly change integration state. `/healthz` is liveness; `/readyz` checks PostgreSQL. Forgejo publication and reconciliation require `AP_FORGEJO_URL`, `AP_FORGEJO_AUTHORIZATION` and `AP_FORGEJO_CI_CONTEXT`.

First-boot and console routes: `GET /v1/bootstrap/status` reports whether setup is required and which proof is needed; `POST /v1/bootstrap` creates exactly one administrator on a loopback listener or with a valid one-time bootstrap secret, then disables the flow. `POST /v1/admin/sign-in` issues the HTTP-only `ap_admin_session` cookie and returns a session-bound CSRF token in memory; `GET /v1/admin/session` restores session state; `POST /v1/admin/sign-out` revokes it; `POST /v1/admin/reauth` refreshes recent authentication for sensitive changes; `POST /v1/admin/password` changes the password and revokes other sessions. `GET /v1/setup-status` returns the ordered persisted setup checklist and next eligible step without secrets. `GET /console` serves the administrator console shell; management routes use the existing project, provider, model, mapping and worker APIs, with `GET /v1/workers` added for token-free worker inspection. Missing CSRF, expired/revoked sessions and stale re-authentication are rejected. `AP_ADMIN_USER`/`AP_ADMIN_PASSWORD` provision the first administrator at startup; a generated password is printed once and must be changed at first sign-in. Recovery and credential inventory are documented in the [admin console knowledge note](../knowledge/admin-console.md).

The control plane manages a ChatGPT browser connection, encrypted OpenAI-compatible API connections, a model catalog, and project mappings for `planning`, `development`, and `bugfix`. An administrator starts ChatGPT sign-in with `POST /v1/chatgpt/connect` and opens the returned URL on the control-plane host or through a local port forward. The callback is bound to `127.0.0.1`. `GET` and `DELETE /v1/chatgpt/connection` inspect or disconnect it. `POST /v1/providers`, `GET /v1/providers`, and `PUT /v1/providers/{id}` manage compatible API endpoints and keys; read responses omit keys. `POST /v1/models`, `PUT /v1/models/{id}`, and `GET /v1/models` manage provider-linked model IDs and runtime slugs. `PUT /v1/projects/{id}/models/{kind}` and `GET /v1/projects/{id}/models` set and inspect per-project choices. Task definitions must include `workloadKind`; provider and model fields are rejected.

`GET /settings/models` (also `/settings/chatgpt`) serves the loopback-only administrator page. It accepts the admin token in memory, calls `GET /v1/chatgpt/credential-key` for status and `POST /v1/chatgpt/credential-key` to generate or import the shared encryption key, then can start ChatGPT browser sign-in or connect an OpenAI-compatible API such as DeepSeek. The key API returns only status. The key is stored in a private control-plane state file, outside PostgreSQL and Git. A new key cannot replace one protecting an existing connection; recovery import must decrypt every stored connection first.

For a low-cost bugfix setup, connect provider ID `deepseek` at `https://api.deepseek.com` with its API key, add catalog model ID `cheap-bugfix` with provider `deepseek` and model slug [`deepseek-flash`](https://api-docs.deepseek.com/quick_start/pricing/), then map the project's `bugfix` kind to `cheap-bugfix`. The repository task still says only `"workloadKind":"bugfix"`. The compatible endpoint must implement OpenAI Chat Completions with streaming and tools; this first OpenCode path does not promise every OpenAI-compatible extension.

An administrator creates a pending worker with `POST /v1/workers`, then gives its one-time enrollment token to the worker through a runtime secret. `POST /v1/workers/enroll` returns the worker token once. The worker stores it in `AP_WORKER_CREDENTIAL_FILE` (mode 0600) outside Git. Admins can inspect workers and pause, resume, revoke, or rotate their token. Claims require the active enrolled identity, and heartbeat and completion require the attempt owner. A claim returns a pinned provider/model and an attempt-scoped inference grant. The worker invokes project-pinned OpenCode through the loopback `/v1/inference/{attempt}/responses` or `/v1/inference/{attempt}/chat/completions` proxy. Real provider credentials remain encrypted in control-plane storage. This proxy and the `disposable-fixture` worker profile currently require loopback; the deployment worker remains disabled.

Implemented routes:

- `POST /v1/projects`; `GET /v1/projects`; `GET /v1/projects/{id}`
- `POST /v1/projects/{id}/tasks`; `GET /v1/tasks/{id}`
- `POST /v1/approvals`; `GET /v1/approvals?jobId=...`
- `POST /v1/workers`; `POST /v1/workers/enroll`; `POST /v1/workers/{id}/claim`
- `POST /v1/providers`; `GET /v1/providers`; `PUT /v1/providers/{id}`; `POST /v1/models`; `GET /v1/models`; `PUT /v1/models/{id}`
- `PUT /v1/projects/{id}/models/{kind}`; `GET /v1/projects/{id}/models`
- `POST /v1/attempts/{id}/heartbeat`; `POST /v1/attempts/{id}/complete`
- `GET /v1/jobs/{id}`; `POST /v1/jobs/{id}/publish`; `POST /v1/jobs/{id}/reconcile`
- `POST /v1/events/forgejo`; `GET /healthz`; `GET /readyz`

For Forgejo HTTP repositories, a runnable claim also carries `gitURL`, a separate 64-character `gitToken`, and the configured service user's commit name and email. `gitURL` is a loopback control-plane `/v1/git/{attempt}/{owner}/{repo}.git` URL without embedded credentials. Git smart HTTP requests require the attempt grant and the enrolled worker credential in `X-Agent-Worker`; the control plane checks the active lease, repository and `ap-<jobId>` push ref before forwarding with its private Forgejo service-user token. Wrong worker, wrong repository, expired lease and protected-branch push are rejected before forwarding. Worker Git config and remote URLs contain no long-lived Forgejo credential. The repository-scoped token is loaded from `AP_FORGEJO_AUTHORIZATION_FILE`, a private regular file, for the joined fixture. Rotating or revoking the Forgejo token blocks new Git grants and publication until the private file is replaced and the control plane restarts; active attempts then fail closed. The [M1 operator walkthrough](../knowledge/m1-operator-walkthrough.md) contains the verified request sequence.

The worker supports the explicitly selected disposable fixture profile only. The project flake supplies OpenCode. n8n is absent from the control-plane runtime path.

Later proposed routes:

- Worker UUID/token registration, activation and wait-for-active behavior; see `openspec/changes/02-worker-token-registration`.
- Task/spec issues for capability mismatches and protected-path stops; see `openspec/changes/04-project-agent-policy`.
- Project bot API keys and scoped request/push/comment grants; see `openspec/changes/05-project-bot-credentials`.
- Project/environment secret definitions and short-lived test grants; see `openspec/changes/06-secret-broker`.
- Planning, code-review and spec-review tasks; see `openspec/changes/08-planning-review-agents`.
- Stable-branch change scanning, active-change/task/blocker projections, delivery-queue status and continuation; see `openspec/changes/06a-change-delivery-queue`.
- Authenticated `/explain` and `/review` comment triggers and Request Changes corrections; see `openspec/changes/09-review-comment-triggers`.
- POST /tasks/{id}/cancel; POST /tasks/{id}/retry
- POST /attempts/{id}/events; POST /projects/{id}/pause; POST /projects/{id}/resume
- GET /projects/{id}/status; GET /attempts/{id}

Later API work includes request idempotency keys, normalized n8n event authentication, outbox delivery, and broader worker events. The M1 control plane remains authoritative for approvals and integration. Worker claims cannot supply human approval or CI evidence. The active M1 fixture uses separate admin and worker bearer tokens and a signed Forgejo ingress; installation credentials are not embedded in repository files.
