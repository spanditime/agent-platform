# Agent Platform repository guide

This repository defines and will implement a reusable Go control plane and workers for approved software development and governance work. It does not provide a Git forge, CI engine, LLM runtime, workflow engine, production deployment, or host provisioning. n8n is optional; the control-plane API must support the core flow without it.

Start with the [specification index](agent-platform-spec.md), [vision](docs/product/vision.md), [roadmap](docs/product/roadmap.yaml), and [architecture](docs/architecture/README.md). The roadmap marks the current milestone. `openspec/specs/` holds implemented, accepted behavior; `openspec/changes/` holds proposals. Never call a proposed capability delivered. Read the relevant [OpenSpec configuration](openspec/config.yaml) and use the generated skill in `.agents/skills/` for proposal, exploration, application, sync, or archive. Do not copy OpenSpec's native skills into project skills.

Select a declarative role from `.agents/roles/`; its listed available skills are generated under `.agents/skills/`, while its planned skills are in the [skill backlog](docs/knowledge/skill-backlog.yaml). Load only the role, policy, change, and specs relevant to the assignment. `agents/` is reserved for shared platform roles and skills distributed to future managed projects, separate from this repository's local development roles. Follow the [manual lifecycle](docs/governance/manual-lifecycle.md). [Governance policy](docs/governance/policy.yaml) defines approval boundaries. Material requirement, roadmap, architecture, and security changes require human review through Git. Agents cannot approve their own integration or merge protected branches.

Keep domain logic independent of transports, storage, and provider SDKs. The Go control plane owns scheduling, leases, approvals, and integration decisions; worker agents and n8n do not. Managed repositories supply their agent executable through a pinned flake; this platform flake supplies development tools only.

Run the relevant available target from [Taskfile.yml](Taskfile.yml); planned commands are documented there and must not be reported as operational. For each OpenSpec change, keep a concise `changelog.md` in its change directory. Update it as tasks complete with work actually done, validation actually run and material limitations; keep future work in `tasks.md`, and retain the log when archiving. Report tests actually run, skipped checks, blockers, assumptions, and the next eligible task. Do not treat unverified interfaces as facts; record evidence in `docs/knowledge/` and decisions in `docs/decisions/`.

## Numbered iterations

Every active OpenSpec change is a numbered iteration. Create it as `openspec/changes/NN-kebab-case/`, where `NN` is a zero-padded two-digit sequence number allocated in planned implementation order. When an iteration must be inserted between two existing numbers without renumbering them, append a lowercase letter, for example `06a-kebab-case`. Use the full directory name, including the prefix, in OpenSpec commands, roadmap `changeRefs`, documentation links and branch names.

- Allocate the next whole number after the highest currently allocated number. Insert a suffixed iteration (`06a`, `06b`) immediately after its base number and before the next whole number.
- Numbers are stable and never reused. A suffixed iteration is distinct from its base: `06` and `06a` are different iterations. If an iteration is dropped, record that outcome in its changelog or archive it rather than giving its number to another change.
- Keep numbers contiguous for planned work while the plan is active; gaps are acceptable only when a reserved iteration is documented in the roadmap.
- Archive a numbered change as `openspec/changes/archive/YYYY-MM-DD-NN-kebab-case/`. The original number remains in the archived name; existing archives created before this convention keep their current names.
- `scripts/validate-project.mjs` rejects an active change directory that is not numbered and rejects duplicate sequence numbers. Fix the directory name and all references instead of bypassing the check.
