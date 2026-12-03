# Repository layout

```text
cmd/control-plane/
cmd/agent-worker/
cmd/environment-worker/
internal/domain/
internal/application/
internal/scheduler/
internal/store/postgres/
internal/transport/http/
internal/worker/
internal/adapters/{forgejo,git,opencode,environments}/
internal/governance/
contracts/{project,task,job,result,finding}/
.agents/{roles,skills}/
agents/{roles,skills}/
integrations/n8n/{workflows/,README.md,configuration.schema.json}
migrations/
templates/managed-project/
openspec/
docs/{architecture,decisions,product,knowledge,governance}/
planning/tasks/
.forgejo/workflows/
tests/integration/
AGENTS.md
project.yaml
Taskfile.yml
flake.nix
```

Keep domain logic independent of HTTP, SQL and provider SDKs. Use interfaces at external boundaries, not for every internal type. Use Go standard library HTTP and a PostgreSQL driver such as pgx; choose and pin compatible versions during bootstrap. Provide SQL migrations, structured logs and configuration validation. Do not commit credentials.
