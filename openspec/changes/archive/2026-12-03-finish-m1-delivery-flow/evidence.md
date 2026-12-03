# M1 delivery evidence

Disposable local run on 2026-12-03. Command: `task validate:integration`, specifically `tests/fixtures/forgejo/m1-runner.sh`. The fixture removes its temporary database, Forgejo instance, Actions Runner and repositories after the run. Values below are redacted identifiers from that run; no token, password, key or authorization header is included.

| Field | Observed value |
| --- | --- |
| Project | `fixture` |
| Stable source commit | `7b9cdbd1e8faceddc78488fa1ac1f0fe905ba50a` |
| Task revision | `1` |
| Job ID | `8e6f5496e60366c436782e2388171357` |
| Worker ID | `fixture-worker` |
| Attempt ID | `562d2e9027490de54bb7fb2ca05bbd9f` |
| Fencing token | `1` |
| Model ID / revision | `fixture-model` / `1` |
| Mapping revision | `1` |
| OpenCode version | `2.4.1` |
| Forgejo version | `17.0.2` |
| Forgejo service identity | `agent-service` (non-site-admin) |
| Pushed branch | `ap-8e6f5496e60366c436782e2388171357` |
| Pushed head | `2168dbb01c69b8e71769946d0253c7a175941fbb` |
| Pull request | `#2` in `fixture/fixture` |
| Independent CI | Forgejo Actions `ci / test (pull_request)` status `success`, status ID `4`, workflow run `4` |
| Reviewer approval | Forgejo review by `reviewer` on the exact head plus API approval `a7775abca9d95b958e1576dc6ce956f1` |
| Observed merge commit | `96bcafd5535c3b80f13c5b3afe319d8c9bc0cff8` |
| Final integration state | `merged` |

The same run verified that the worker cloned and pushed only through the attempt-scoped Git broker, that the commit author and committer were `Agent Platform Service <agent-service@example.invalid>`, that wrong worker, wrong repository, expired lease and protected-branch push were rejected, that publication was idempotent across a control-plane restart, that a wrong head and missing branch protection were rejected, and that duplicate reconciliation remained idempotent. The fixture also checked that enrollment, worker, service and provider credentials did not appear in worker/control-plane logs, attempt results or local Git config.

## Not verified

- A live ChatGPT account sign-in and a live external provider call. The automated path uses a local OpenAI-compatible provider mock.
- Production worker transport, isolation and deployment. `services.agent-platform.agent-worker.enable` remains `false`.
- n8n. It is absent from the M1 path.
