# Changelog — 07-dogfood-first-change

Concise record of actual work, validation run and material limitations.

## 2026-12-18 — real OpenCode + DeepSeek worker validation

- Added an opt-in real-provider validation script
  `scripts/test-real-deepseek-worker.sh` that runs the real project-flake
  OpenCode agent against the live DeepSeek API through the control-plane
  loopback inference proxy (replaces the mock with `https://api.deepseek.com`).
- Added an opt-in `AP_OPENCODE_REASONING_EFFORT` worker setting that injects an
  OpenAI-compatible `reasoning_effort` body field into the claim-scoped
  OpenCode model config; empty leaves provider defaults unchanged. Added unit
  coverage in `internal/adapters/opencode/adapter_extra_test.go`.
- Added temp git-ignored `test.env` (defaults: `deepseek-flash`,
  `AP_OPENCODE_REASONING_EFFORT=low`); `test.env` is excluded via `.gitignore`.
- Validation actually run:
  - `bash scripts/test-deepseek-worker-fixture.sh` — passed (hermetic mock baseline).
  - `bash scripts/test-real-deepseek-worker.sh` — passed against live
    `https://api.deepseek.com` with `deepseek-flash` and low reasoning; attempt
    `completed`, real commit produced, no credential leakage.
  - `go test ./internal/adapters/opencode/...`, `go vet`, `go build ./cmd/...` — passed.
  - `task validate:fast` — passed (coverage gate passed; compose scenarios
    skipped as not requested).
- Evidence recorded in `docs/knowledge/real-open-code-deepseek-validation.md`.

## Material limitations

- Full `06e` Forgejo/runner sandbox-in-sandbox stack, `06f` manual-session CLI
  and `14` continuous scheduling are not implemented in this change; their
  tasks remain open. Only the worker/OpenCode/live-provider path was validated.
- `test.env` still holds the temporary key locally (git-ignored); delete after
  use.
