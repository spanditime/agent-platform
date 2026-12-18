#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
fixture_dir="$(mktemp -d /tmp/agent-platform-m1-pg.XXXXXX)"
cleanup() {
  if [[ -f "$fixture_dir/data/postmaster.pid" ]]; then
    pg_ctl -D "$fixture_dir/data" -m immediate stop >/dev/null 2>&1 || true
  fi
  rm -rf "$fixture_dir"
}
trap cleanup EXIT
initdb -D "$fixture_dir/data" --no-instructions --auth=trust >/dev/null
pg_ctl -D "$fixture_dir/data" -o "-c listen_addresses='' -c unix_socket_directories=$fixture_dir -p 55433" -l "$fixture_dir/server.log" start >/dev/null
for migration in migrations/*.up.sql; do psql -X -h "$fixture_dir" -p 55433 -d postgres -v ON_ERROR_STOP=1 -f "$migration" >/dev/null; done
AP_TEST_DATABASE_URL="postgresql://localhost/postgres?host=$fixture_dir&port=55433" go test ./cmd/control-plane -run 'TestPostgres' -count=1 -v -covermode=atomic -coverprofile="$fixture_dir/postgres.cover"
node scripts/check-coverage.mjs --suite postgres --profile "$fixture_dir/postgres.cover"
