#!/usr/bin/env bash
set -euo pipefail
fixture_dir="$(mktemp -d /tmp/agent-platform-m1-worker.XXXXXX)"
cleanup() {
  kill "${control_pid:-}" 2>/dev/null || true
  wait "${control_pid:-}" 2>/dev/null || true
  if [[ -f "$fixture_dir/data/postmaster.pid" ]]; then pg_ctl -D "$fixture_dir/data" -m immediate stop >/dev/null 2>&1 || true; fi
  rm -rf "$fixture_dir"
}
trap cleanup EXIT
initdb -D "$fixture_dir/data" --no-instructions --auth=trust >/dev/null
pg_ctl -D "$fixture_dir/data" -o "-c listen_addresses='' -c unix_socket_directories=$fixture_dir -p 55434" -l "$fixture_dir/server.log" start >/dev/null
psql -X -h "$fixture_dir" -p 55434 -d postgres -v ON_ERROR_STOP=1 -f migrations/000001_bootstrap.up.sql >/dev/null
go build -o "$fixture_dir/control-plane" ./cmd/control-plane
go build -o "$fixture_dir/agent-worker" ./cmd/agent-worker
mkdir "$fixture_dir/repo"
cp templates/managed-project/flake.nix templates/managed-project/flake.lock "$fixture_dir/repo/"
git -C "$fixture_dir/repo" init -q
git -C "$fixture_dir/repo" -c user.name=Fixture -c user.email=fixture@example.invalid add .
git -C "$fixture_dir/repo" -c user.name=Fixture -c user.email=fixture@example.invalid commit -qm baseline
baseline="$(git -C "$fixture_dir/repo" rev-parse HEAD)"
export AP_DATABASE_URL="postgresql://localhost/postgres?host=$fixture_dir&port=55434"
export AP_LISTEN_ADDR=127.0.0.1:39124 AP_ADMIN_TOKEN=fixture-admin AP_WORKER_TOKEN=fixture-worker
unset AP_INTEGRATION_TOKEN
"$fixture_dir/control-plane" >"$fixture_dir/control.log" 2>&1 & control_pid=$!
for _ in $(seq 1 50); do
  if curl -fsS http://127.0.0.1:39124/readyz >/dev/null 2>&1; then break; fi
  sleep 0.1
done
curl -fsS -X POST http://127.0.0.1:39124/v1/projects -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data "{\"id\":\"fixture\",\"repositoryUrl\":\"$fixture_dir/repo\",\"credentialRef\":\"none\",\"stableBranch\":\"main\",\"sourceRevision\":\"$baseline\"}" >/dev/null
curl -fsS -X POST http://127.0.0.1:39124/v1/projects/fixture/tasks -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data "{\"id\":\"work\",\"revision\":1,\"sourceCommit\":\"$baseline\",\"bootstrap\":true,\"definition\":{\"id\":\"work\",\"revision\":1,\"projectId\":\"fixture\",\"scope\":\"Respond with one word\"}}" >/dev/null
set +e
AP_CONTROL_PLANE_URL=http://127.0.0.1:39124 AP_WORKER_ID=fixture-worker AP_EXECUTION_PROFILE=disposable-fixture AP_WORKER_MODEL=invalid/none "$fixture_dir/agent-worker" >"$fixture_dir/worker.log" 2>&1
worker_status=$?
set -e
if [[ "$worker_status" == 0 ]]; then echo 'Expected invalid model fixture to fail' >&2; exit 1; fi
captured="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT result->'captured'->>'executableVersion' FROM attempts WHERE state='failed' LIMIT 1")"
if [[ "$captured" != '2.4.1' ]]; then cat "$fixture_dir/worker.log" >&2; echo "OpenCode version not captured: $captured" >&2; exit 1; fi
recorded_baseline="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT result->'captured'->>'baselineCommit' FROM attempts LIMIT 1")"
if [[ "$recorded_baseline" != "$baseline" ]]; then echo 'Exact baseline not captured' >&2; exit 1; fi
echo 'API-to-worker fixture captured project-flake OpenCode 2.4.1 and exact baseline (expected invalid-model failure)'
