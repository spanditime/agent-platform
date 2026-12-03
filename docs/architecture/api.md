# API contract (M1 HTTP JSON /v1)

The implemented M1 routes are described in [OpenAPI](../../contracts/openapi.yaml). Project registration, bootstrap submission and approval management use `AP_ADMIN_TOKEN`; claims and attempt updates use `AP_WORKER_TOKEN`. Direct Forgejo webhook ingress uses `X-Forgejo-Delivery` and an HMAC-SHA256 `X-Forgejo-Signature` with `AP_FORGEJO_WEBHOOK_SECRET`. Signed webhook payloads enter the inbox and never directly change integration state. `/healthz` is liveness; `/readyz` checks PostgreSQL. Forgejo publication and reconciliation require `AP_FORGEJO_URL`, `AP_FORGEJO_AUTHORIZATION` and `AP_FORGEJO_CI_CONTEXT`.

Implemented routes:

- `POST /v1/projects`; `GET /v1/projects`; `GET /v1/projects/{id}`
- `POST /v1/projects/{id}/tasks`; `GET /v1/tasks/{id}`
- `POST /v1/approvals`; `GET /v1/approvals?jobId=...`
- `POST /v1/workers/register`; `POST /v1/workers/{id}/claim`
- `POST /v1/attempts/{id}/heartbeat`; `POST /v1/attempts/{id}/complete`
- `GET /v1/jobs/{id}`; `POST /v1/jobs/{id}/publish`; `POST /v1/jobs/{id}/reconcile`
- `POST /v1/events/forgejo`; `GET /healthz`; `GET /readyz`

The worker supports the explicitly selected disposable fixture profile only. The project flake supplies OpenCode. n8n is absent from the control-plane runtime path.

Later proposed routes:

- POST /tasks/{id}/cancel; POST /tasks/{id}/retry
- POST /attempts/{id}/events; POST /projects/{id}/pause; POST /projects/{id}/resume
- GET /projects/{id}/status; GET /attempts/{id}

Later API work includes request idempotency keys, normalized n8n event authentication, outbox delivery, and broader worker events. The M1 control plane remains authoritative for approvals and integration. Worker claims cannot supply human approval or CI evidence. The active M1 fixture uses separate admin and worker bearer tokens and a signed Forgejo ingress; installation credentials are not embedded in repository files.
