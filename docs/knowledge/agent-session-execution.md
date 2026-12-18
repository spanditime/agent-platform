# Agent session execution evidence

Status: implemented in iteration `13-agent-session-execution`, synced into `openspec/specs/agent-execution/spec.md` and archived as `openspec/changes/archive/2026-12-18-13-agent-session-execution/` (pending human Git review and merge).

## Verified interface

- On 2026-12-18, `nix develop path:./templates/managed-project --command opencode run --help` (OpenCode 2.4.1) exposed `--session`/`-s` to continue or create a session id and `--format json` newline-delimited events carrying top-level `sessionID`. `tools/fixtures` mock runs showed the tool name is `shell` with a `command` argument, which allowed the fixtures to create a real worker-identity commit inside the attempt checkout.
- The worker starts a session without `--session`, captures the `sessionID` from the JSON events, and resumes the conversation with `--session <id>` for pre-commit fix turns or explicit resume. Cancellation terminates the confined command and reports a cancelled session/attempt; termination marks an active session terminated.

## Implemented boundary

- `internal/adapters/opencode`: worker-owned `Session` (start/continue/resume/cancel/terminate), bounded event summaries, final state, attempt-claim provider config cleanup and token redaction.
- `internal/domain/projectexecution`: validates `validation.preCommit` / aliases and `execution.maxFixAttempts` from `project.yaml`.
- `cmd/agent-worker/execution.go`: git identity setup, clean-tree/committed-diff inspection, symlink-aware scope/policy guard, in-sandbox pre-commit command loop, fix-attempt limit, permanent failure fields and worker-side push to `refs/heads/ap-<jobId>`. Agent command environments contain only the inference token and isolated runtime environment, never worker/Git broker credentials.
- `contracts/project/schema.json`, `project.yaml`, `templates/managed-project/project.yaml` and `tests/compose/repository/project.yaml` declare the pre-commit command list; `scripts/validate-project.mjs` validates it and the fix-attempt bound.

## Tests and fixtures

- OpenCode adapter tests: session start/resume using `--session`, event parsing, cancellation via `Session.Cancel`, terminate state, claim redaction.
- Worker tests: cancellation, dirty tree, checks pass, checks fail then agent fixes in a new commit and resumes the same session id, missing checks fail closed before launch, fix-limit permanent non-retryable result with no published branch, sandbox cleanup and no credential leakage into agent environment.
- Disposable OpenCode/Forgejo worker fixtures (`scripts/test-deepseek-worker-fixture.sh`, `scripts/test-agent-policy-fixture.sh`, `tests/fixtures/secrets/external-service.sh`, `tests/fixtures/forgejo/m1-runner.sh`) now drive a second `shell` tool turn that commits the agent change so the worker's clean-tree and publication checks are exercised end to end.
- Added `tests/fixtures/session/session-loop.sh` (wired into `task validate:integration`): a real OpenCode session commits a failing revision, the in-sandbox pre-commit check rejects it, the worker resumes the same session with the failure prompt, the agent fixes and commits, and the worker publishes the fixed attempt branch while leaving `main` unchanged.

## Limitations

- Resume across a worker process crash/new sandbox is not yet automatic; it relies on the eventual attempt-recovery/lease flow and persisted result metadata. Within an attempt, fix turns and explicit session resume reuse the session id.
- The pre-commit commands run in the sandbox image/process environment; they are not a substitute for full independent CI.
- Real Docker Sandboxes image execution of the session/fix loop still needs the minimal deployment verification in iteration `07-dogfood-first-change`.
