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

The repository declares its pre-commit checks in `project.yaml` under `validation` (extended with a `preCommit` / before_scripts entry). The worker runs them inside the sandbox at the attempt's revision and only publishes a passing revision. A missing required check fails closed.

## Fix loop and limits

A failed check returns the error to the agent as new session context; the agent fixes it in a new commit and the checks re-run. The loop is bounded by a declared fix-attempt limit (per task, from the project policy). Reaching the limit stops the attempt with the last error for human attention.

## Recovery and consistency

- A cancelled or failed session leaves the workspace and sandbox cleaned up (see `11-docker-sandbox-execution`).
- The worker reconciles an in-flight attempt after restart using the fencing token; it never publishes twice.
- Each fix attempt is a distinct commit on the attempt's branch, so evidence is preserved.

## Open research

- Exact `project.yaml` shape for `before_scripts` and the fix-attempt limit.
- Whether the pre-commit checks run in-sandbox only, or also against the worker's own checkout.
- How the fix-attempt limit interacts with the scheduler's retry policy (transient vs permanent failures).
