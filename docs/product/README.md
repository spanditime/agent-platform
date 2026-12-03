# Product direction

See the [vision](vision.md), [goals](goals.yaml), [requirements map](requirements.md), [traceability conventions](traceability.md), and machine-readable [roadmap](roadmap.yaml). The detailed approved target remains in the linked source sections below.

Build a reusable, self-hosted Go application that continuously schedules approved software development and governance work. The control-plane API supports project registration, task submission, execution and approvals without n8n. Telegram via n8n is an optional channel; Forgejo reviews remain authoritative for PR integration. Agents cannot approve their own integration. Each project has one authoritative Git repository for approved knowledge and code; PostgreSQL holds runtime state, while Forgejo holds review and merge state.

## Scope boundaries

The platform orchestrates existing Forgejo, Actions Runner, OpenCode, model providers, Git, and PostgreSQL services. n8n is the selected deployment integration layer, not a core runtime dependency. It does not replace those services, provision host infrastructure, deploy production automatically, or upgrade itself. Native/systemd execution is the initial target. Containers and VMs are optional isolation backends. Cloud model use requires project policy.

## Delivery order

| Milestone | Outcome |
| --- | --- |
| M0 | Define worker runtime capability and project flake contract, verify interfaces, scaffold Go, migrations, schemas, Nix and Taskfile |
| M1 | One authorized bootstrap task through worker, runtime, PR, independent CI and human merge |
| M2 | First-boot admin and console, worker UUID/token, confined execution, project agent policy, bot API keys, secret broker, active-change/task/blocker index, automatic change delivery queue, first real dogfooded change, then continuous DAG scheduling, leases, cancellation, retry and n8n feedback |
| M3 | Git-backed project contract, traceability, read-only planning agents, code review and spec review |
| M4 | Speculative draft work, reconciliation, approval invalidation, `/explain` and `/review` comment triggers, Request Changes correction and rebase |
| M5 | Restricted application environments and cleanup |
| M6 | Lessons and retrospective improvement |
| M7 | Audits, scoped findings and strategic reporting |
| M8 | Multiple projects/workers and controlled dogfooding |

M0 and M1 are implemented and archived; accepted behavior lives in [`openspec/specs/`](../../openspec/specs/). M2 planning starts with the setup console, worker autonomy, confined execution, role/model enforcement and a first dogfooded change. Detailed acceptance criteria are in the [roadmap](roadmap.md).
