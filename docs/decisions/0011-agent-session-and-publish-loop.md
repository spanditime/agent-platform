# 0011 — Worker-owned agent session and publish loop

Status: implemented by iteration `13-agent-session-execution`, archived as `openspec/changes/archive/2026-12-18-13-agent-session-execution/` (pending human Git review and merge).

## Decision

- The worker owns an OpenCode session. It starts the initial run, continues or resumes the same conversation with `opencode run --session <id>` after a pre-commit failure or interruption, can cancel or terminate the running command, and records bounded session events plus a final state (`completed`, `cancelled`, `failed`, `terminated`). `--session` is a verified interface of the pinned project-flake OpenCode 2.4.1.
- The agent works only in its confined workspace and may commit locally; it never receives Git broker/worker credentials. The worker validates that the committed tree is clean, that `HEAD` descends from the baseline and differs from it, and that changed paths satisfy the pinned role/policy scopes with symlink resolution. Only then does the worker push `HEAD` to `refs/heads/ap-<jobId>` through the attempt-scoped broker or local fixture repository.
- `project.yaml` declares a separate lightweight `validation.preCommit` command list (single argv list or list of argv lists; `beforeScripts`/`before_scripts` accepted as aliases) validated by `contracts/project/schema.json`. For `docker-sandboxes`, the worker fails closed before launching an agent when the list is missing or empty. Commands run inside the sandbox at the attempt revision; their output is bounded evidence.
- `execution.maxFixAttempts` (default 3, bounded 0–100; optional task-definition override) bounds the fix loop. Each failure is returned to the same session with a new commit expected; the failing revision is never published. Reaching the limit stops the attempt with the last error and records `permanentFailure: true`, `retryable: false` and `failureKind: fix_limit_reached` in the attempt result, and the control plane marks the job failed so a fresh attempt is not scheduled for that task revision.
- A dirty tree, no committed change, baseline mismatch, protected/out-of-scope change or failing/missing check stops the attempt without branch publication. Existing secret redaction covers session events, errors and results.

## Consequences

- Agents must commit their work (the worker supplies the configured commit identity in the attempt checkout); uncommitted edits are treated as a dirty tree. This is stricter than M1's disposable fixture handler, which was replaced by worker-owned publication for all profiles.
- A pre-commit check failure is an in-attempt repair signal, not a transient scheduler retry. Only a bounded number of repair turns occur before human attention is required.
- Independent CI remains authoritative for full validation; `validation.preCommit` is intentionally lightweight and runnable inside the execution sandbox.
- Cross-process attempt resume after a worker crash still depends on attempt recovery/leases; this iteration provides session resume/continuation within a worker-owned attempt and preserves the session identifier/events in the result for that recovery.
