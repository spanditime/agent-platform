#!/usr/bin/env bash
set -euo pipefail

fixture_dir="$(mktemp -d /tmp/agent-platform-pg.XXXXXX)"
cleanup() {
  if [[ -f "$fixture_dir/data/postmaster.pid" ]]; then
    pg_ctl -D "$fixture_dir/data" -m immediate stop >/dev/null 2>&1 || true
  fi
  rm -rf "$fixture_dir"
}
trap cleanup EXIT

initdb -D "$fixture_dir/data" --no-instructions --auth=trust >/dev/null
pg_ctl -D "$fixture_dir/data" -o "-c listen_addresses='' -c unix_socket_directories=$fixture_dir -p 55432" -l "$fixture_dir/server.log" start >/dev/null
for migration in migrations/*.up.sql; do psql -X -h "$fixture_dir" -p 55432 -d postgres -v ON_ERROR_STOP=1 -f "$migration" >/dev/null; done
actual_tables="$(psql -X -A -t -h "$fixture_dir" -p 55432 -d postgres -c "SELECT count(*) FROM pg_catalog.pg_tables WHERE schemaname = 'public'")"
if [[ "$actual_tables" != "15" ]]; then
  echo "expected 15 application tables, found $actual_tables" >&2
  exit 1
fi
echo 'All migrations applied to disposable PostgreSQL cluster (15 tables)'
