# Bootstrap and first vertical slice (M0/M1)

Source: `docs/product/roadmap.md` (M0/M1), `docs/architecture/api.md`, `docs/architecture/scheduling-and-workers.md`, `docs/architecture/execution-and-integration.md`, and `docs/decisions/0001-project-supplied-agent-runtime.md`. This proposal records the intended change; completed work is recorded in [changelog.md](changelog.md).

Capability traceability: `project-registry` derives from `docs/product/project-contract.md` and `docs/architecture/api.md`; `worker-management` derives from `docs/architecture/scheduling-and-workers.md` and ADR 0001; `integration-gates` derives from `docs/architecture/execution-and-integration.md` and `docs/architecture/api.md`.

## Why

The repository contains an approved implementation direction but no application or verified integration contracts. The first change establishes a reviewable foundation and proves one authorized task can reach a human-controlled merge.

## What changes

- Define worker runtime capability and a managed-project flake that supplies OpenCode; verify its versioned interface from inside the disposable project devShell. Verify Forgejo, runner, OpenSpec and n8n interfaces before implementing their adapters.
- Scaffold the proposed Go executables and component directories, configuration validation, migrations, schemas, the platform development flake, managed-project flake template and Taskfile.
- Implement one bootstrap task path: registration, authorized submission, worker claim, execution, result capture, PR publication, independent CI observation and human merge observation.
- Demonstrate restart recovery, duplicate event safety and unauthorized merge rejection with a disposable project.

## Scope

M0 research and bootstrap precede M1 implementation. The M1 path must work through the API alone. Telegram, speculative execution, environment provisioning and multi-project scheduling remain later milestones. No production deployment or protected-branch merge is part of this change.

## Dependencies and approval

M0 integration evidence and isolation decisions gate M1 adapter work. The managed repository flake must supply OpenCode; the platform flake supplies development tooling only. This proposal is for human review before substantial implementation. M1 delivery requires independent CI and a separate human integration decision for the exact reviewed revision.

## Verification approach

Use deterministic domain and fake-adapter tests first, real PostgreSQL tests for claims and fencing, and disposable Forgejo/runner/OpenCode fixtures for external behavior. Run `task validate:fast` as the local entry point; full and integration validation become required as those fixtures land. Record commands, versions, skips and revision-bound evidence. No n8n instance is required for the core M1 flow.

## Impact

Adds the first runtime, database schema, API surface, worker protocol, contract schemas and test fixtures. External APIs and security boundaries remain open until research evidence is recorded.
