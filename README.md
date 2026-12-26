# Agent Platform

Self-hosted Go platform for scheduling software development and governance work. The [implementation specification index](agent-platform-spec.md) links the decomposed approved direction; third-party interfaces still require verification.

## Repository map

| Path | Purpose |
| --- | --- |
| `openspec/specs/` | Accepted, implemented behavior from reviewed and archived changes |
| `openspec/changes/` | Numbered proposed iterations (`NN-kebab-case`); completed changes and their changelogs are under [`archive/`](openspec/changes/archive/) |
| `project.yaml`, `flake.nix`, `Taskfile.yml` | Provisional managed-project contract and reproducible development/validation entry points |
| `.agents/` | Generated OpenSpec skills and project role guidance |
| `docs/product/` | Scope, roadmap, and project contract |
| `docs/architecture/` | Component boundaries, data, execution, and integration design |
| `docs/decisions/`, `docs/knowledge/`, `docs/governance/` | Decisions, research evidence and policy views |
| `contracts/` | Versioned project, task, job, result, and finding schemas |
| `agents/` | Planned shared role and skill packaging for managed projects |
| `integrations/n8n/` | Optional deployment workflows and configuration schema |
| `migrations/`, `templates/`, `tests/` | Database, managed-project, and integration assets |

M0 established the [Go and schema foundation](docs/knowledge/m0-scaffold.md). M1 carried an API-submitted task through project-flake OpenCode execution, PR publication, independent Forgejo Actions, review and observed merge; its accepted behavior is now in [`openspec/specs/`](openspec/specs/). The [operator walkthrough](docs/knowledge/m1-operator-walkthrough.md) lists the verified local commands and limits. The [admin console note](docs/knowledge/admin-console.md) documents first-boot administrator creation, sessions, setup status, credential safety and recovery. The [documentation index](docs/README.md) maps the design. Run `nix develop` for pinned tools, then `task validate:fast` or `task validate:full` for the available checks. Production worker isolation and external model credentials remain outside the verified fixture profile. The [side-by-side sbx deployment note](docs/knowledge/sbx-side-by-side-deployment.md) records the manual side-by-side helper, minimal deployment smoke and current deployment blockers. The [first in-use operator runbook](docs/knowledge/first-in-use-operator-runbook.md) collects the current bootstrap, queue, worker, live-model and manual-CLI commands; `scripts/sbx-in-sbx-deployment.sh` is the sandbox-in-sandbox deployment harness (it skips with an explicit reason when sibling microVM creation is unavailable).
