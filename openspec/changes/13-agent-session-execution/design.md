# Design

## Context

The worker protocol already covers claim, heartbeat, cancellation and result capture. This iteration defines the session-to-publish loop: the worker owns the agent session, publishes the work, verifies the tree, runs declared pre-commit checks, and bounds the fix loop.

## Session and publish loop

```
claim (role/model/isolation pinned)
   |
   v
+---------------------------------------------+
| worker starts agent session (sandbox)        |
|   agent works                                 |
+----------------------+----------------------+
                       |
                       v
        +---------------------------+
        | validate git tree clean    | --dirty--> stop + report
        +------------+--------------+
                     |
                     v
        +---------------------------+
        | run pre-commit checks     | --fail--> return error to agent
        | (before_scripts)          |           -> agent fixes (new commit)
        +------------+--------------+           -> retry until limit
                     |
                     v
        +---------------------------+
        | worker publishes branch   |
        +---------------------------+
```

The worker, not the agent, pushes. The agent holds no stable-branch credentials.

## Declared validity checks

The repository declares a lightweight, separate pre-commit check list in `project.yaml` under `validation.preCommit` (a `before_scripts` command list), distinct from the full `validation` map. It should be fast enough to run repeatedly in the fix loop (format, build, targeted unit tests), while the full `validation` targets remain the L2 independent-CI checks. The worker runs `validation.preCommit` inside the sandbox at the attempt's revision and only publishes a passing revision. A missing required pre-commit list (when the execution profile requires checks) fails closed.

## Fix loop and limits

A failed check returns the error to the agent as new session context; the agent fixes it in a new commit and the checks re-run. The loop is bounded by a declared fix-attempt limit (per task, from the project policy). Reaching the limit stops the attempt with the last error for human attention.

## Recovery and consistency

- A cancelled or failed session leaves the workspace and sandbox cleaned up (see `11-docker-sandbox-execution`).
- The worker reconciles an in-flight attempt after restart using the fencing token; it never publishes twice.
- Each fix attempt is a distinct commit on the attempt's branch, so evidence is preserved.

## Open research

- Exact `project.yaml` shape for `validation.preCommit` and the fix-attempt limit (schema lives in `contracts/project/schema.json`).
- Whether the pre-commit checks run in-sandbox only, or also against the worker's own checkout (lean toward in-sandbox, since the sandbox is the execution boundary).
- How the fix-attempt limit interacts with the scheduler's retry policy: a pre-commit failure is a *permanent within-attempt* failure (surfaced to the agent for a fix), not a transient scheduler retry; decide where the boundary is recorded so the scheduler does not re-dispatch the same task as a new attempt after the limit is reached.
