# Technology stack

Status: approved target. Exact compatible versions and external interfaces remain M0 research.

| Technology | Intended use | Source |
| --- | --- | --- |
| Go | Control plane and workers | [Components](components.md) |
| PostgreSQL | Authoritative operational state | [Domain and persistence](domain-and-persistence.md) |
| Forgejo and Actions Runner | Git review, merge observation and independent CI | [Execution and integration](execution-and-integration.md) |
| OpenCode | Project-supplied agent executable invoked by worker | [ADR 0001](../decisions/0001-project-supplied-agent-runtime.md) |
| Nix flakes | Platform development shell and pinned managed-project environment | [Isolation](isolation-and-environments.md) |
| OpenSpec | Behavioral specs and proposed changes | [Project contract](../product/project-contract.md) |
| Taskfile | Validation command interface | [Validation](validation.md) |
| n8n | Optional deployment integration | [Components](components.md) |

Ollama, configurable cloud models, MCP and Git are selected interfaces in the [scope](../product/scope.md). No provider or model ID is hardcoded.
