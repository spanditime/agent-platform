# Optional n8n integration

n8n is the selected deployment channel for Telegram intake, approval messages, Forgejo event normalization and notifications. It calls authenticated control-plane APIs. The application must operate through its API when n8n is unavailable.

n8n does not decide task eligibility or integration eligibility, manage dependencies, workers, leases or speculative branches, own approval state, or execute agents. The Go control plane validates and records every control decision.

The planned workflow files are `workflows/telegram-ingestion.json`, `workflows/telegram-approvals.json`, `workflows/forgejo-events.json` and `workflows/notifications.json`. M2 will add them after validating import format, credentials and end-to-end delivery. The workflow directory is currently a scaffold.

M0 verified the n8n 2.39.6 node descriptors and [proposed normalized event fixtures](../../tests/fixtures/n8n/). Workflow import and end-to-end delivery remain M2 work; no workflow in this directory is currently executable.
