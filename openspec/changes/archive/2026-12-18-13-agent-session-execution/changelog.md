# Implementation changelog

Records completed work on this change. Planned work remains in `tasks.md`.

## 2026-12-18 — Worker-owned session, publication and pre-commit fix loop

- Added worker-owned OpenCode sessions in `internal/adapters/opencode`: `StartSession`, `Resume`/`Continue` using `opencode run --session <id>` (verified against pinned OpenCode 2.4.1), `Cancel`, `Terminate`, bounded event summaries from JSON events, final session state, claim provider config cleanup and inference-token redaction.
- Added `internal/domain/projectexecution` to parse and validate `validation.preCommit` (single argv command or command list; `beforeScripts`/`before_scripts` aliases) and `execution.maxFixAttempts` (default 3, bounded 0–100) from `project.yaml`. Updated `contracts/project/schema.json`, `project.yaml`, `templates/managed-project/project.yaml`, `tests/compose/repository/project.yaml` and `scripts/validate-project.mjs`. Missing/empty pre-commit checks fail closed for `docker-sandboxes` before sandbox launch.
- Replaced the fixture-only publisher with worker-side attempt publication in `cmd/agent-worker`: the worker configures local Git identity (no credentials in config/URLs), the agent commits locally with no worker/Git-broker credentials in its environment, and the worker validates a clean worktree, a committed descendant revision with changes, symlink-resolved allowed/protected path scopes, then pushes `HEAD` to `refs/heads/ap-<jobId>` through the attempt-scoped broker or local fixture repository.
- Implemented the in-sandbox pre-commit loop: checks run at the attempt revision, failures are returned to the same session with a fix prompt, the agent must commit a new revision, and publication occurs only after passing checks. Result evidence now includes session id/state/events, pre-commit check results, fix attempts, publication branch/head and dirty-tree files.
- Reaching `execution.maxFixAttempts` stops without publication and records `permanentFailure: true`, `retryable: false`, `failureKind: fix_limit_reached` and the last error. The control plane marks such completions failed even with exit 0, stops the delivery-queue item with a permanent non-retryable blocker reason, returns the permanent flags, and never re-dispatches that task revision.
- Added tests: OpenCode session start/resume/event parsing/cancel/terminate; worker cancellation, dirty tree, checks pass, checks fail then fix with `--session` resume, missing checks fail-closed, fix-limit permanent result/no publication, credential isolation and branch publication; projectexecution parser/schema validation; PostgreSQL permanent-failure completion/queue blocker/no-redispatch. Added disposable fixture `tests/fixtures/session/session-loop.sh` (wired into `validate:integration`) exercising a real OpenCode session fix turn through the worker. Updated existing worker mocks to commit via OpenCode's `shell` tool.
- Documented the decision in [ADR 0011](../../../../docs/decisions/0011-agent-session-and-publish-loop.md), evidence in [agent session execution](../../../../docs/knowledge/agent-session-execution.md), and updated project-contract, scheduling/worker, execution/integration, decision and knowledge indexes.
- Roadmap M2 already referenced `openspec/changes/13-agent-session-execution`, `agent-session-execution` and `REQ-EXE-001`..`005`; verified without a duplicate roadmap edit.

Validation actually run on 2026-12-18 (via `nix develop path:.`; no live provider account or real Docker Sandboxes deployment):

- `task validate:fast` — passed (project, specs, contracts, architecture, protected-path hook, Go tests, unit coverage 26.46% vs 18.4% baseline, vet).
- `task validate:postgres` — passed (local startup, migrations, all `TestPostgres*` including `TestPostgresPermanentFailureNotRedispatched`, PostgreSQL coverage 68.39% vs 68.33% baseline).
- `bash tests/fixtures/session/session-loop.sh` — passed (pre-commit failure returned to same OpenCode session, fix committed and published to attempt branch; stable branch unchanged).
- `bash scripts/test-deepseek-worker-fixture.sh`, `bash scripts/test-agent-policy-fixture.sh`, `bash scripts/test-worker-fixture.sh` and `bash tests/fixtures/secrets/external-service.sh` — passed through the fake-sbx shim.

Material limitations:

- Session resume across a worker crash/new sandbox is not automatic yet; this iteration resumes/continues within the worker-owned attempt and records session metadata for future attempt recovery/lease handling.
- Real Docker Sandboxes image execution of the session/fix loop remains part of the minimal deployment verification in `07-dogfood-first-change`.
- Pre-commit commands run in the sandbox command environment and are not a replacement for independent CI validation.
