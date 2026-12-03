#!/usr/bin/env bash
set -euo pipefail
fixture_dir="$(mktemp -d /tmp/agent-platform-local-startup.XXXXXX)"
port="$(node -e 'const s=require("net").createServer();s.listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')"
cleanup() {
  kill "${control_pid:-}" 2>/dev/null || true
  wait "${control_pid:-}" 2>/dev/null || true
  if [[ -f "$fixture_dir/pgdata/postmaster.pid" ]]; then pg_ctl -D "$fixture_dir/pgdata" -m immediate stop >/dev/null 2>&1 || true; fi
  rm -rf "$fixture_dir"
}
trap cleanup EXIT
initdb -D "$fixture_dir/pgdata" --no-instructions --auth=trust >/dev/null
pg_ctl -D "$fixture_dir/pgdata" -o "-c listen_addresses='' -c unix_socket_directories=$fixture_dir -p 55436" -l "$fixture_dir/postgres.log" start >/dev/null
for migration in migrations/*.up.sql; do psql -X -h "$fixture_dir" -p 55436 -d postgres -v ON_ERROR_STOP=1 -f "$migration" >/dev/null; done
go build -o "$fixture_dir/control-plane" ./cmd/control-plane
export AP_DATABASE_URL="postgresql://localhost/postgres?host=$fixture_dir&port=55436"
export AP_LISTEN_ADDR="127.0.0.1:$port"
export AP_ADMIN_TOKEN=fixture-admin
unset AP_INTEGRATION_TOKEN AP_FORGEJO_URL AP_FORGEJO_AUTHORIZATION AP_FORGEJO_AUTHORIZATION_FILE AP_CHATGPT_CREDENTIAL_KEY
"$fixture_dir/control-plane" >"$fixture_dir/control.log" 2>&1 & control_pid=$!
ready=no
for _ in $(seq 1 100); do
  if curl -fsS "http://127.0.0.1:$port/readyz" >"$fixture_dir/readyz.json" 2>/dev/null; then ready=yes; break; fi
  sleep 0.1
done
if [[ "$ready" != yes ]]; then cat "$fixture_dir/control.log" >&2; echo 'Control plane did not become ready' >&2; exit 1; fi
healthz="$(curl -fsS "http://127.0.0.1:$port/healthz")"
if [[ "$healthz" != *'"status":"alive"'* ]]; then echo "Unexpected liveness response: $healthz" >&2; exit 1; fi
if [[ "$(cat "$fixture_dir/readyz.json")" != *'"status":"ready"'* ]]; then echo "Unexpected readiness response: $(cat "$fixture_dir/readyz.json")" >&2; exit 1; fi
denied="$(curl -sS -o "$fixture_dir/denied.json" -w '%{http_code}' "http://127.0.0.1:$port/v1/projects")"
if [[ "$denied" != 401 ]]; then echo "Admin route without a token returned $denied" >&2; exit 1; fi
authorized="$(curl -sS -o "$fixture_dir/projects.json" -w '%{http_code}' -H "Authorization: Bearer $AP_ADMIN_TOKEN" "http://127.0.0.1:$port/v1/projects")"
if [[ "$authorized" != 200 ]]; then echo "Authorized project read returned $authorized: $(cat "$fixture_dir/projects.json")" >&2; exit 1; fi
echo 'Local API startup verified: PostgreSQL migrations applied, /healthz and /readyz passed, an unauthenticated admin request returned 401, and an authenticated read returned 200 without n8n or Forgejo'
