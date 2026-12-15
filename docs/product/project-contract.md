# Authoritative data and project contract

One authoritative Git repository per project. Approved vision, roadmap, requirements, architecture, ADRs, plans, tasks, lessons, confirmed findings, skills, code and tests live together. OpenSpec owns specifications/change proposals; additional structured metadata covers scheduling and traceability. The platform indexes approved records from stable Git revisions; it does not silently edit or override them. Proposed changes enter reviewed PRs. Runtime queues, attempts, locks, evidence and approvals are persisted in PostgreSQL/artifact storage. Forgejo is authoritative for integration reviews and merge status.

Each OpenSpec change keeps a concise `changelog.md` of completed implementation work, actual validation and material limitations once implementation starts. `tasks.md` remains the plan and task checklist. The changelog follows the change into the archive and is not an operational queue or a substitute for revision-bound test evidence.

Project manifest (proposed v1alpha1, validate with JSON Schema when the contract is implemented). The repository's [provisional manifest](../../project.yaml) extends this example with development environment, role, governance and validation references for dogfooding. Those added fields are not yet a validated platform API:

```yaml
apiVersion: platform/v1alpha1
kind: Project
metadata:
  id: example
repository:
  stableBranch: main
knowledge:
  specs: openspec/specs
  changes: openspec/changes
  tasks: planning/tasks
  roadmap: docs/product/roadmap.yaml
  architecture: docs/architecture
  lessons: docs/governance/lessons
execution:
  profile: docker-sandbox
  maxParallelAgents: 2
validation:
  fast: [task, 'validate:fast']
  full: [task, 'validate:full']
  integration: [task, 'validate:integration']
applicationEnvironment:
  provider: none
speculation:
  enabled: false
  maxDepth: 2
  maxPendingChanges: 5
```

Installation registration supplies repository URL and credential reference. Repository policy may tighten but never relax installation security. Treat repository commands as untrusted code; execute only in approved isolation. Validate paths against traversal/symlink escapes. Task records contain ID, revision, project, requirement IDs, scope, acceptance criteria, priority, execution dependencies, integration dependencies, conflict keys, workload kind and required approval references. The M2 role proposal adds machine-checkable model capabilities and write scopes: accepted specs, roadmap, governance policy, role files and the manifest are human-owned protected paths, and a coding attempt that needs to change them must stop and report an issue rather than rewrite them silently. Initial manual task submission is an explicitly marked bootstrap mode; later Git-approved tasks are authoritative.

The M2 proposals add `.agent-platform/agents.yml` as the project-owned agent runtime policy, project-scoped bot API keys for request/push/comment actions, and secret references resolved through a control-plane secret broker. The repository references secrets by name; it never stores their values. M3 adds the active-change contract: the platform scans the stable branch, treats non-archived numbered OpenSpec changes with complete approved artifacts as candidates, persists their tasks and blockers as a rebuildable projection, and queues eligible work. Repository knowledge remains authoritative; the platform never edits a change to make it eligible. For the current bootstrap API, `workloadKind` is required in each task definition and may be `planning`, `development`, or `bugfix`. Model IDs, provider names, endpoints, and credentials are configured by administrators in control-plane settings. A repository task cannot override that mapping. ChatGPT uses browser sign-in; OpenAI-compatible APIs such as DeepSeek use an encrypted control-plane API key.
