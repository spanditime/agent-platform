# Real OpenCode + DeepSeek worker validation evidence

Status: validated 2026-12-18 on branch `07-dogfood-first-change`. This is a
live external-provider validation that complements the hermetic mock fixture
`scripts/test-deepseek-worker-fixture.sh`. No API keys, worker tokens or
authorization headers are included in this record.

## Purpose

Prove that the real project-flake OpenCode agent executable can run a worker
attempt through the control-plane loopback inference proxy against the live
DeepSeek API (not a mock), with low reasoning effort, and that the temporary
provider credential is sealed and never leaks into logs or attempt results.

## Verified environment

- OpenCode `2.4.1` resolved from `templates/managed-project/flake.nix`
  (`nix develop path:<fixture-repo> --command opencode --version`).
- Go 1.27.4, PostgreSQL 17, Node 24.22.3, Nix 2.34.9 from the repository devShell.
- Provider: `deepseek`, base URL `https://api.deepseek.com`, API key supplied
  through a git-ignored `test.env` and sealed in `api_providers`.
- Model: `deepseek-flash` (DeepSeek-V4.1-Flash), capabilities
  `coding`, `tool-use`, `structured-output`.
- Reasoning effort: `low` passed as an OpenAI-compatible `reasoning_effort`
  body field in the claim-scoped OpenCode config
  (`AP_OPENCODE_REASONING_EFFORT=low`).

## Command

```bash
# test.env (git-ignored, local only) sets:
#   AP_DEEPSEEK_API_KEY=...
#   AP_DEEPSEEK_BASE_URL=https://api.deepseek.com
#   AP_DEEPSEEK_MODEL=deepseek-flash
#   AP_OPENCODE_REASONING_EFFORT=low
bash scripts/test-real-deepseek-worker.sh
```

## Observed result

- Worker registered capabilities while pending, waited for activation, then
  claimed the bootstrapped bugfix task.
- Real OpenCode drove `deepseek-flash` through
  `POST /v1/inference/<attempt>/chat/completions` → upstream
  `https://api.deepseek.com/chat/completions`.
- The agent created `agent-result.txt` containing `agent-produced` and
  committed it; the worker recorded exact baseline and head commit
  `11f659e60…` and the attempt reached `completed`.
- Reasoning tokens were consumed (`tokens.reasoning` non-zero in
  `step-finish` events), confirming a real model round-trip rather than the
  scripted mock.
- The temporary DeepSeek key and the worker token did not appear in the worker
  or control-plane logs or in stored attempt results.

## Material limitations

- This exercises the worker→OpenCode→control-plane-proxy→live-provider path in
  the `disposable-fixture` execution profile with a synthetic managed-repo
  fixture. It does not yet exercise the full `06e` sandbox-in-sandbox
  Forgejo/runner stack or the `06f` manual-session CLI.
- OpenCode version in the project flake is `2.4.1`; the host `sbx` template
  currently ships `2.6.4`, a version skew already noted in
  `sbx-side-by-side-deployment.md`.
- The validation script is opt-in (requires external credentials and egress)
  and is intentionally not part of `validate:integration`.
