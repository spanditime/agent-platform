# Agent Platform

Self-hosted Go platform for scheduling software development and governance work. The [implementation specification index](agent-platform-spec.md) links the decomposed approved direction; third-party interfaces still require verification.

## Repository map

| Path | Purpose |
| --- | --- |
| `openspec/specs/` | Accepted, implemented behavior (empty until the first change is delivered) |
| `openspec/changes/` | Proposed changes, including the [M0/M1 change](openspec/changes/bootstrap-control-plane/proposal.md) |
| `project.yaml`, `flake.nix`, `Taskfile.yml` | Provisional managed-project contract and reproducible development/validation entry points |
| `.agents/` | Generated OpenSpec skills and project role guidance |
| `docs/product/` | Scope, roadmap, and project contract |
| `docs/architecture/` | Component boundaries, data, execution, and integration design |
| `docs/decisions/`, `docs/knowledge/`, `docs/governance/` | Decisions, research evidence and policy views |
| `contracts/` | Versioned project, task, job, result, and finding schemas |
| `agents/` | Planned shared role and skill packaging for managed projects |
| `integrations/n8n/` | Optional deployment workflows and configuration schema |
| `migrations/`, `templates/`, `tests/` | Database, managed-project, and integration assets |

M0 established the [Go and schema foundation](docs/knowledge/m0-scaffold.md). The M1 disposable fixture now carries an API-submitted task through project-flake OpenCode execution, PR publication, independent Forgejo Actions, review and observed merge. The fixture runs without n8n; the [operator walkthrough](docs/knowledge/m1-operator-walkthrough.md) lists the verified local commands and limits. The [documentation index](docs/README.md) maps the design. Run `nix develop` for pinned tools, then `task validate:fast` or `task validate:full` for the available checks. Production worker isolation and external model credentials are outside the verified fixture profile.
