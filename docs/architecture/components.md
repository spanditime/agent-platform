# Component boundaries

| Component | Responsibility |
|---|---|
| Control plane | Project registry, task graph, scheduling, leases, approval gates, reconciliation, operational API, admin console, bot identities, secret broker, governance and projections |
| Agent worker | Claim authorized jobs, prepare confined workspace, launch runtime, collect results, enforce cancellation and cleanup |
| Planning/review agents | Read-only exploration, code review and spec review; produce findings, never approve or rewrite accepted requirements |
| Environment worker | Provision and destroy approved application environments independently of agent runtime |
| Forgejo adapter | Read repository and PR state, publish branches/PRs, observe reviews/checks; no policy decisions |
| OpenCode adapter | Headless agent invocation, structured events, cancellation, model/role configuration |
| n8n integration | Optional Telegram, transcription, webhook normalization, notifications and periodic triggers; forwards authenticated requests to the control-plane API |
| Forgejo Actions Runner | Independent validation; never trust agent-reported test success |
| PostgreSQL | Authoritative operational state, transactional transitions, leases, inbox/outbox |

Start with a modular monolith and separate Go executables, not microservices. Workers communicate through authenticated HTTP; only the control plane accesses its database. n8n is the selected deployment integration layer, not a runtime dependency: the core application remains fully functional when n8n is unavailable. n8n never determines task eligibility, manages dependency graphs, allocates workers, maintains leases, manages speculative branches, decides integration eligibility, owns authoritative approval state or executes agents. Those responsibilities belong to the Go control plane. n8n and Forgejo databases are not application APIs.
