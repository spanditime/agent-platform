# Repository layout

```text
cmd/control-plane/
cmd/control-plane/web/            # loopback settings page; setup console proposal extends it
cmd/agent-worker/
cmd/environment-worker/           # explicit M5 placeholder
internal/domain/
internal/application/
internal/scheduler/               # empty until the M2 scheduler proposal
internal/store/postgres/
internal/transport/http/
internal/worker/{runtime,workspace}/
internal/adapters/{forgejo,git,opencode,environments}/
internal/governance/
contracts/{project,task,job,result,finding,event}/
.agents/{roles,skills}/           # generated OpenSpec skills and declarative roles
.agent-platform/agents.yml        # proposed project agent runtime/capability policy
agents/{roles,skills}/            # shared packaging for future managed projects
integrations/n8n/{workflows/,README.md,configuration.schema.json}
migrations/
templates/managed-project/
openspec/{specs,changes}/
docs/{architecture,decisions,product,knowledge,governance}/
planning/tasks/
nix/{packages,modules}/
scripts/
tests/{fixtures,integration}/
.forgejo/workflows/
AGENTS.md
project.yaml
Taskfile.yml
flake.nix
```

Accepted capability behavior lives in `openspec/specs/`; completed implementation records move to `openspec/changes/archive/`. The setup console, worker join-request flow, confined execution profile and role/model policy are proposed under `openspec/changes/` and are not part of the current runtime until accepted.

Keep domain logic independent of HTTP, SQL and provider SDKs. Use interfaces at external boundaries, not for every internal type. Use Go standard library HTTP and a PostgreSQL driver such as pgx; choose and pin compatible versions during bootstrap. Provide SQL migrations, structured logs and configuration validation. Do not commit credentials.
