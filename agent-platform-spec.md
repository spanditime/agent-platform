# Agent Platform — implementation specification

Version: 0.1.0 | Status: proposed implementation baseline

This specification is organized into the product, architecture and decision documents below. The repository's OpenSpec changes describe proposed implementation slices; accepted implemented behavior belongs in `openspec/specs/`.

- [Scope and invariants](docs/product/scope.md)
- [Component boundaries](docs/architecture/components.md)
- [Repository layout](docs/architecture/repository-layout.md)
- [Authoritative data and project contract](docs/product/project-contract.md)
- [Domain model and persistence](docs/architecture/domain-and-persistence.md)
- [Scheduling and worker protocol](docs/architecture/scheduling-and-workers.md)
- [API contract (initial HTTP JSON /v1)](docs/architecture/api.md)
- [Execution and integration](docs/architecture/execution-and-integration.md)
- [Isolation and environment management](docs/architecture/isolation-and-environments.md)
- [Agent roles and governance](docs/product/governance.md)
- [Delivery milestones and acceptance](docs/product/roadmap.md)
- [Testing and definition of done](docs/architecture/validation.md)
- [Instructions for Codex](docs/decisions/working-agreement.md)

M0 and M1 are implemented and archived. Accepted behavior is in [`openspec/specs/`](openspec/specs/), and the implementation record is retained under [`openspec/changes/archive/`](openspec/changes/archive/). The next milestone is M2: make the platform operable and safe enough to dogfood a real change in this repository, then add continuous scheduling.
