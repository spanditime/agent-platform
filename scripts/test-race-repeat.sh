#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

echo "Running race detector across Go packages..."
go test -race ./... -count=1

echo "Running repeated deterministic unit suites (count=5)..."
go test ./internal/domain/... ./internal/adapters/... ./cmd/agent-worker -count=5

for required in initdb pg_ctl psql; do
  if ! command -v "$required" >/dev/null 2>&1; then
    echo "PostgreSQL tool $required is required for repeated PostgreSQL stabilization checks" >&2
    exit 1
  fi
done

work_dir="$(mktemp -d /tmp/agent-platform-race-repeat.XXXXXX)"
cleanup() {
  if [[ -f "$work_dir/data/postmaster.pid" ]]; then
    pg_ctl -D "$work_dir/data" -m immediate stop >/dev/null 2>&1 || true
  fi
  rm -rf "$work_dir"
}
trap cleanup EXIT
pg_port="$(node -e 'const s=require("net").createServer();s.listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')"
initdb -D "$work_dir/data" --no-instructions --auth=trust >/dev/null
pg_ctl -D "$work_dir/data" -o "-c listen_addresses='' -c unix_socket_directories=$work_dir -p $pg_port" -l "$work_dir/server.log" start >/dev/null
for migration in migrations/*.up.sql; do
  psql -X -h "$work_dir" -p "$pg_port" -d postgres -v ON_ERROR_STOP=1 -f "$migration" >/dev/null
done

echo "Running race-checked PostgreSQL integration suite..."
AP_TEST_DATABASE_URL="postgresql://localhost/postgres?host=$work_dir&port=$pg_port" \
  go test -race ./cmd/control-plane -run 'TestPostgres' -count=1

echo "Running repeated stateful PostgreSQL suites (count=3)..."
AP_TEST_DATABASE_URL="postgresql://localhost/postgres?host=$work_dir&port=$pg_port" \
  go test ./cmd/control-plane -run 'TestPostgres(ChangeQueue|Secret|Bootstrap|APIProvider|AdminConsole)' -count=3

echo "Race and repeated-run validation passed"
