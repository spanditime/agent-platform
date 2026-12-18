#!/usr/bin/env bash
set -euo pipefail
fixture_dir="$(mktemp -d /tmp/agent-platform-m1-worker.XXXXXX)"
mkdir -p "$fixture_dir/bin"
install -m 755 tests/fixtures/isolation/fake-sbx.sh "$fixture_dir/bin/sbx"
export PATH="$fixture_dir/bin:$PATH"
export AP_FAKE_SBX_STATE="$fixture_dir/sbx-state"
cleanup() {
  kill "${control_pid:-}" "${mock_pid:-}" "${worker_pid:-}" 2>/dev/null || true
  wait "${control_pid:-}" "${mock_pid:-}" "${worker_pid:-}" 2>/dev/null || true
  if [[ -f "$fixture_dir/data/postmaster.pid" ]]; then pg_ctl -D "$fixture_dir/data" -m immediate stop >/dev/null 2>&1 || true; fi
  rm -rf "$fixture_dir"
}
trap cleanup EXIT
initdb -D "$fixture_dir/data" --no-instructions --auth=trust >/dev/null
pg_ctl -D "$fixture_dir/data" -o "-c listen_addresses='' -c unix_socket_directories=$fixture_dir -p 55434" -l "$fixture_dir/server.log" start >/dev/null
for migration in migrations/*.up.sql; do psql -X -h "$fixture_dir" -p 55434 -d postgres -v ON_ERROR_STOP=1 -f "$migration" >/dev/null; done
go build -o "$fixture_dir/control-plane" ./cmd/control-plane
go build -o "$fixture_dir/agent-worker" ./cmd/agent-worker
mkdir "$fixture_dir/repo"
cp templates/managed-project/flake.nix templates/managed-project/flake.lock templates/managed-project/project.yaml "$fixture_dir/repo/"
git -C "$fixture_dir/repo" init -q
git -C "$fixture_dir/repo" -c user.name=Fixture -c user.email=fixture@example.invalid add .
git -C "$fixture_dir/repo" -c user.name=Fixture -c user.email=fixture@example.invalid commit -qm baseline
baseline="$(git -C "$fixture_dir/repo" rev-parse HEAD)"
export AP_DATABASE_URL="postgresql://localhost/postgres?host=$fixture_dir&port=55434"
export AP_LISTEN_ADDR=127.0.0.1:39124 AP_ADMIN_TOKEN=fixture-admin
export AP_CHATGPT_CREDENTIAL_KEY="$(head -c 32 /dev/urandom | base64 -w0)"
export AP_CHATGPT_INFERENCE_URL=http://127.0.0.1:39125/v1/responses
node -e 'require("http").createServer((req,res)=>{res.statusCode=400;res.end("fixture rejected")}).listen(39125,"127.0.0.1")' >"$fixture_dir/mock.log" 2>&1 & mock_pid=$!
unset AP_INTEGRATION_TOKEN
"$fixture_dir/control-plane" >"$fixture_dir/control.log" 2>&1 & control_pid=$!
for _ in $(seq 1 50); do
  if curl -fsS http://127.0.0.1:39124/readyz >/dev/null 2>&1; then break; fi
  sleep 0.1
done
node scripts/fixture-agent-policy.mjs fixture "$fixture_dir/repo" "$baseline" "$fixture_dir/project.json"
curl -fsS -X POST http://127.0.0.1:39124/v1/projects -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data-binary @"$fixture_dir/project.json" >/dev/null
curl -fsS -X POST http://127.0.0.1:39124/v1/projects/fixture/tasks -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data "{\"id\":\"work\",\"revision\":1,\"sourceCommit\":\"$baseline\",\"bootstrap\":true,\"definition\":{\"id\":\"work\",\"revision\":1,\"projectId\":\"fixture\",\"scope\":\"Respond with one word\",\"workloadKind\":\"development\"}}" >/dev/null
curl -fsS -X POST http://127.0.0.1:39124/v1/models -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"id":"fixture-model","modelSlug":"gpt-5.3-codex","enabled":true,"capabilities":["coding","tool-use","structured-output"]}' >/dev/null
curl -fsS -X PUT http://127.0.0.1:39124/v1/projects/fixture/models/development -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"modelId":"fixture-model"}' >/dev/null
ciphertext="$(node tests/fixtures/chatgpt/seed-local-connection.mjs)"
psql -X -h "$fixture_dir" -p 55434 -d postgres -v ON_ERROR_STOP=1 -c "INSERT INTO chatgpt_connections(id,client_id,host_id,subject,email,scopes,token_ciphertext,expires_at,revision) VALUES('default','oaiapp_fixture','fixture','fixture','fixture@example.invalid',ARRAY['chatgpt.tokens.use.direct'],decode('$ciphertext','hex'),now()+interval '1 hour',1)" >/dev/null
curl -fsS -X POST http://127.0.0.1:39124/v1/workers -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{}' >"$fixture_dir/worker.json"
worker_id="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).id)' "$fixture_dir/worker.json")"
worker_token="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).workerToken)' "$fixture_dir/worker.json")"
install -m 600 /dev/null "$fixture_dir/worker-token"
printf '%s\n' "$worker_token" > "$fixture_dir/worker-token"
AP_CONTROL_PLANE_URL=http://127.0.0.1:39124 AP_WORKER_ID="$worker_id" AP_EXECUTION_PROFILE=disposable-fixture AP_WORKER_TOKEN_FILE="$fixture_dir/worker-token" "$fixture_dir/agent-worker" >"$fixture_dir/worker.log" 2>&1 &
worker_pid=$!
for _ in $(seq 1 100); do
  registered_capability="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT capabilities->>'runtime' FROM workers WHERE id='$worker_id'")"
  if [[ "$registered_capability" == "opencode" ]]; then break; fi
  sleep 0.1
done
if [[ "$registered_capability" != "opencode" ]]; then cat "$fixture_dir/worker.log" >&2; echo 'Worker did not register capabilities while pending' >&2; exit 1; fi
sleep 0.3
if ! kill -0 "$worker_pid" 2>/dev/null; then cat "$fixture_dir/worker.log" >&2; echo 'Pending worker exited instead of waiting for activation' >&2; exit 1; fi
pending_attempts="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT count(*) FROM attempts WHERE worker_id='$worker_id'")"
if [[ "$pending_attempts" != "0" ]]; then echo 'Pending worker claimed before activation' >&2; exit 1; fi
curl -fsS -X POST "http://127.0.0.1:39124/v1/workers/$worker_id/active" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{}' >/dev/null
set +e
wait "$worker_pid"
worker_status=$?
worker_pid=""
set -e
if [[ "$worker_status" == 0 ]]; then echo 'Expected mock inference failure' >&2; exit 1; fi
captured="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT result->'captured'->>'executableVersion' FROM attempts WHERE state='failed' LIMIT 1")"
if [[ "$captured" != 2.4.1 ]]; then cat "$fixture_dir/worker.log" >&2; echo "OpenCode version not captured: $captured" >&2; exit 1; fi
recorded_baseline="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT result->'captured'->>'baselineCommit' FROM attempts LIMIT 1")"
if [[ "$recorded_baseline" != "$baseline" ]]; then echo 'Exact baseline not captured' >&2; exit 1; fi
if rg -Fq "$worker_token" "$fixture_dir/worker.log" "$fixture_dir/control.log"; then echo 'Worker token leaked into fixture log' >&2; exit 1; fi
if psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT coalesce(string_agg(result::text, ''), '') FROM attempts" | rg -Fq "$worker_token"; then echo 'Worker token leaked into attempt result' >&2; exit 1; fi
echo "API-to-worker fixture waited while pending, activated, captured project-flake $captured and exact baseline (expected mock inference failure)"
