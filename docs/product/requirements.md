# Product requirements map

Status: approved target. M0 and M1 are implemented and accepted in [`openspec/specs/`](../../openspec/specs/); later milestone requirements remain targets.

| Area | Source | Current record |
| --- | --- | --- |
| Project registry and bootstrap task submission | [Project contract](project-contract.md) | [project-registry spec](../../openspec/specs/project-registry/spec.md) |
| Worker identity, enrollment and execution | [Scheduling and worker protocol](../architecture/scheduling-and-workers.md) | [worker-management spec](../../openspec/specs/worker-management/spec.md), [worker-registration spec](../../openspec/specs/worker-registration/spec.md) |
| Provider/model catalog and project mapping | [Project contract](project-contract.md) | [model-catalog spec](../../openspec/specs/model-catalog/spec.md) |
| API and integration gates | [API contract](../architecture/api.md), [execution and integration](../architecture/execution-and-integration.md) | [integration-gates spec](../../openspec/specs/integration-gates/spec.md) |
| Change implementation records | [Traceability](traceability.md) | [project-workflow spec](../../openspec/specs/project-workflow/spec.md) |
| Packaging and service modules | [Deployment packaging](../architecture/deployment-packaging.md) | [application-packaging spec](../../openspec/specs/application-packaging/spec.md) |
| Admin bootstrap, console and project/model management | [API contract](../architecture/api.md) | Archived M2 iteration [01-admin-console](../../openspec/changes/archive/2026-12-16-01-admin-console/proposal.md) |
| Worker UUID/token registration and isolation | [Scheduling and worker protocol](../architecture/scheduling-and-workers.md), [isolation](../architecture/isolation-and-environments.md) | Archived M2 iteration [02-worker-token-registration](../../openspec/changes/archive/2026-12-16-02-worker-token-registration/proposal.md); Docker Sandboxes execution direction [10-code-factory-operating-model](../../openspec/changes/archive/2026-12-16-10-code-factory-operating-model/proposal.md) |
| Project agent policy and role/model capabilities | [Project contract](project-contract.md) | Archived M2 iteration [04-project-agent-policy](../../openspec/changes/archive/2026-12-16-04-project-agent-policy/proposal.md) |
| Project bot identities and scoped API keys | [Execution and integration](../architecture/execution-and-integration.md) | Archived M2 iteration [05-project-bot-credentials](../../openspec/changes/archive/2026-12-16-05-project-bot-credentials/proposal.md) |
| Secret broker for external-service tests | [Isolation and environments](../architecture/isolation-and-environments.md) | M2 proposal [06-secret-broker](../../openspec/changes/archive/2026-12-18-06-secret-broker/proposal.md) |
| Active-change discovery, task/blocker index and delivery queue | [Project contract](project-contract.md), [scheduling](../architecture/scheduling-and-workers.md) | M2 proposal [06a-change-delivery-queue](../../openspec/changes/archive/2026-12-18-06a-change-delivery-queue/proposal.md) |
| First dogfooded change | [Roadmap](roadmap.yaml) | M2 validation iteration [07-dogfood-first-change](../../openspec/changes/07-dogfood-first-change/proposal.md) |
| Planning, code review and spec review agents | [Governance](governance.md) | M3 proposal [08-planning-review-agents](../../openspec/changes/08-planning-review-agents/proposal.md) |
| Comment triggers and review corrections | [Execution and integration](../architecture/execution-and-integration.md) | M4 proposal [09-review-comment-triggers](../../openspec/changes/09-review-comment-triggers/proposal.md) |
| Governance, audits and learning | [Governance](governance.md) | M6–M7 in [roadmap](roadmap.yaml) |

OpenSpec holds accepted capability requirements for delivered behavior. The roadmap states delivery order; it is not evidence that a capability exists.
