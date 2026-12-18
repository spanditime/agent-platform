# Authoritative data and project contract

One authoritative Git repository per project. Approved vision, roadmap, requirements, architecture, ADRs, plans, tasks, lessons, confirmed findings, skills, code and tests live together. OpenSpec owns specifications/change proposals; additional structured metadata covers scheduling and traceability. The platform indexes approved records from stable Git revisions; it does not silently edit or override them. Proposed changes enter reviewed PRs. Runtime queues, attempts, locks, evidence and approvals are persisted in PostgreSQL/artifact storage. Forgejo is authoritative for integration reviews and merge status.

Each OpenSpec change keeps a concise `changelog.md` of completed implementation work, actual validation and material limitations once implementation starts. `tasks.md` remains the plan and task checklist. The changelog follows the change into the archive and is not an operational queue or a substitute for revision-bound test evidence.

Project manifest (validated with `contracts/project/schema.json`). The repository's [manifest](../../project.yaml) extends this example with development environment, role, governance and validation references for dogfooding:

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
  supportedProfiles: [docker-sandbox]
  maxParallelAgents: 2
  sandbox:
    backend: docker-sandboxes
    kit: docker.io/sbx/opencode:latest
    kits: [docker.io/matthisk/nix-direnv-kit:0.2.0]
    writableAllowlist: [workspace, agent-home, tmp]
    egressAllowlist: [control-plane-inference, git-broker, approved-providers]
    resourceLimits: {cpu: "2", memory: 4Gi, timeout: 30m}
validation:
  fast: [task, 'validate:fast']
  full: [task, 'validate:full']
  integration: [task, 'validate:integration']
  # Lightweight in-sandbox checks run before branch publication; a single
  # command array or a list of command arrays is accepted.
  preCommit:
    - [git, diff, --check]
execution:
  maxFixAttempts: 3
applicationEnvironment:
  provider: none
speculation:
  enabled: false
  maxDepth: 2
  maxPendingChanges: 5
```

Installation registration supplies repository URL and credential reference. Repository policy may tighten but never relax installation security. Treat repository commands as untrusted code; execute only in approved isolation. Validate paths against traversal/symlink escapes. Task records contain ID, revision, project, requirement IDs, scope, acceptance criteria, priority, execution dependencies, integration dependencies, conflict keys, workload kind and required approval references. Roles and the project agent policy are machine-checked. Each role YAML declares `capabilities.requiredModel` from the fixed platform vocabulary (`coding`, `planning`, `review`, `tool-use`, `structured-output`, `vision`, `long-context`) and explicit `writeScopes.allowed` / `writeScopes.protected` paths; a non-read-only role without allowed scopes or any role with traversal/absolute scopes is rejected. Role files are the single source of truth for role capabilities, allowed/protected scopes and read-only status. The repository-owned `.agent-platform/agents.yml` (schema `contracts/agent-policy/schema.json`) selects the OpenCode runtime version, maps workload kinds to role IDs, and declares per-role tool sets, named secret references (never values), repository work policy and sandbox policy; it must not repeat role capabilities/scopes, and optional top-level `protectedPaths` are additive project-wide protections only. The per-attempt sandbox profile — backend, base agent kit, optional mixin kits, writable allowlist, network egress allowlist and resource limits — is declared by the repository in `project.yaml` under `execution.sandbox` (single authority); the worker resolves and enforces that profile for both operator-local and control-plane attempts and refuses an attempt whose profile names an unsupported backend, with no fallback to an unconfined launch. The agent policy no longer declares an isolation profile; any other profile declaration is rejected. Project registration accepts the role and agent-policy documents from the repository snapshot and validates them atomically; malformed policies, unknown capabilities or roles and invalid paths fail with an actionable error and no usable project record.

`validation.preCommit` declares a lightweight command list (accepting `beforeScripts`/`before_scripts` as aliases) that is run inside the sandbox at the attempt revision before any attempt branch is published; it is separate from the full `validation` targets used by independent CI. `execution.maxFixAttempts` bounds how many times a failing pre-commit result is returned to the same OpenCode session for a fix (default 3, bounded 0–100), and a task definition may override it. A dirty worktree, no committed changes, an out-of-scope or protected path, or a missing pre-commit declaration (for `docker-sandboxes`) stops the attempt without publication. A fix-limit failure is recorded as a permanent non-retryable result so the scheduler does not re-dispatch the same task as a fresh attempt.

Accepted specs, the roadmap, governance policy, role definitions, the manifest and `.agent-platform/agents.yml` are human-owned protected paths. At claim time the control plane pins the role, model capability revision and project policy revision, and refuses to claim when the role is unavailable or the mapped enabled model lacks a required capability, recording a task issue instead of substituting a model. The worker and completion path compare normalized and symlink-resolved changed paths against the pinned allowlist and protected list; a protected or out-of-scope change stops publication, preserves evidence and records a spec or task issue. Only an explicitly approved change naming exact protected paths and the matching task base revision (in `task.definition.protectedPathAuthorizations`) authorizes those paths; globs, blank checks and stale revisions are rejected. An independent repository hook (`scripts/check-protected-paths.sh`) enforces the same boundary outside the worker. Initial manual task submission is an explicitly marked bootstrap mode; later Git-approved tasks are authoritative.

The implemented project agent policy declares per-role tool sets, secret references and work/sandbox policies; claims pin them and the worker receives only the declared policy metadata. Iteration `06-secret-broker` implements project/environment secret definitions, metadata-only administrator operations, short-lived one-time grants for approved test steps or role-declared agent-runtime references, fail-closed local/Vault backends and worker redaction; the repository references secrets by name, never values. Project-scoped bot API keys for request/push/comment actions are implemented and archived as iteration `05-project-bot-credentials`, and the secret broker is archived as `openspec/changes/archive/2026-12-18-06-secret-broker/` (pending human Git review and merge). M3 adds the active-change contract: the platform scans the stable branch, treats non-archived numbered OpenSpec changes with complete artifacts and an explicit human-committed `plan-approval.yaml` marker as candidates, persists their tasks and blockers as a rebuildable projection, and queues eligible work. Optional task metadata uses inline `<!-- agent-platform-task: ... -->` comments (`id`, `dependsOn`, `conflictKeys`, `acceptance`/`acceptanceCriteria`, `workloadKind`, `role`, `secrets`, `protectedPaths`); change metadata uses `<!-- agent-platform-change: ... -->`. Repository knowledge remains authoritative; the platform never edits a change to make it eligible. The decision is recorded in [ADR 0009](../decisions/0009-change-delivery-queue.md). For the current bootstrap API, `workloadKind` is required in each task definition and may be `planning`, `development`, or `bugfix`. Model IDs, provider names, endpoints, and credentials are configured by administrators in control-plane settings. A repository task cannot override that mapping. ChatGPT uses browser sign-in; OpenAI-compatible APIs such as DeepSeek use an encrypted control-plane API key.
