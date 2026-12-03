# Architecture

See the [technology stack](technology-stack.md) and [development conventions](development-conventions.md) for cross-cutting choices.

The design starts as a modular Go monolith with separate control-plane, agent-worker, and environment-worker executables. Only the control plane accesses PostgreSQL. Workers use authenticated HTTP. Domain code stays independent of HTTP, SQL and provider SDKs.

| Component | Boundary |
| --- | --- |
| Control plane | Project registry, task graph, scheduling, leases, approvals, reconciliation and API |
| Agent worker | Claims jobs, isolates workspaces, invokes runtime, reports results and cleans up |
| Environment worker | Provisions approved typed environments independently of agent runtime |
| Forgejo adapter | Repository, PR, review and check I/O; no policy decisions |
| OpenCode adapter | Uses the agent executable supplied by the managed repository flake; handles headless invocation, events, cancellation and result capture |
| n8n integration | Optional Telegram and webhook normalization, notifications and triggers; forwards to the API |
| Actions Runner | Independent validation |
| PostgreSQL | Authoritative operational state, transactional transitions, inbox and outbox |

## State and trust

The Go control plane owns task eligibility, dependency graphs, worker allocation, leases, speculative branches, integration eligibility and authoritative approval state. It invokes agent workers through its own protocol. n8n has none of these responsibilities. API clients can operate the core application without n8n.

Execution and integration have separate state machines. A task is delivered only after its required PR merge is observed. Attempts record source, policy and configuration revisions, with immutable results and fencing tokens. Worker claims cannot prove human approval or CI success. Webhooks are authenticated and deduplicated. External actions use an outbox and reconciliation after ambiguous responses.

## Isolation and validation

Workspace isolation, agent security and application environments are distinct. Native execution requires verified filesystem, network, process and resource limits; insufficient isolation blocks execution or selects an approved VM/container profile. L1 workspace checks, L2 independent CI and L3 current-stable validation bind to exact revisions. Human approval applies to the reviewed revision and current integration conditions.

The [specification index](../../agent-platform-spec.md) links the detailed state, protocol, API, speculation, and governance requirements. Those become accepted capability specs through reviewed OpenSpec changes.
