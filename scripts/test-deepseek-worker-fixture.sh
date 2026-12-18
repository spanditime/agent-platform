#!/usr/bin/env bash
set -euo pipefail
fixture_dir="$(mktemp -d /tmp/agent-platform-deepseek-worker.XXXXXX)"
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
cat >"$fixture_dir/mock.mjs" <<'JS'
import http from 'node:http';
import fs from 'node:fs';
let stage = 0;
http.createServer(async (req, res) => {
  if (req.url !== '/chat/completions' || req.headers.authorization !== 'Bearer deepseek-fixture-key') { res.writeHead(401); res.end(); return; }
  fs.appendFileSync(process.argv[2], req.url + '\n');
  let body = ''; for await (const part of req) body += part;
  const parsed = JSON.parse(body);
  if (parsed.model !== 'deepseek-flash' || parsed.stream !== true) { res.writeHead(400); res.end(); return; }
  let delta = { role: 'assistant', content: 'Done.' };
  let toolCall = false;
  if (parsed.tools?.length) {
    if (stage === 0) { stage = 1; toolCall = true; delta = { role: 'assistant', tool_calls: [{ index: 0, id: 'call_1', type: 'function', function: { name: 'write', arguments: JSON.stringify({ path: 'agent-result.txt', content: 'agent-produced\n' }) } }] }; }
    else if (stage === 1) { stage = 2; toolCall = true; delta = { role: 'assistant', tool_calls: [{ index: 0, id: 'call_2', type: 'function', function: { name: 'shell', arguments: JSON.stringify({ command: 'git add -A && git commit -qm "Agent change"' }) } }] }; }
  }
  const chunk = (delta, finish_reason) => ({ id: 'chatcmpl-fixture', object: 'chat.completion.chunk', created: Math.floor(Date.now()/1000), model: 'deepseek-flash', choices: [{ index: 0, delta, finish_reason }] });
  res.setHeader('content-type', 'text/event-stream');
  res.write('data: ' + JSON.stringify(chunk(delta, null)) + '\n\n');
  res.write('data: ' + JSON.stringify(chunk({}, toolCall ? 'tool_calls' : 'stop')) + '\n\n');
  res.end('data: [DONE]\n\n');
}).listen(39125, '127.0.0.1');
JS
node "$fixture_dir/mock.mjs" "$fixture_dir/upstream.calls" >"$fixture_dir/mock.log" 2>&1 & mock_pid=$!
unset AP_INTEGRATION_TOKEN
"$fixture_dir/control-plane" >"$fixture_dir/control.log" 2>&1 & control_pid=$!
for _ in $(seq 1 50); do
  if curl -fsS http://127.0.0.1:39124/readyz >/dev/null 2>&1; then break; fi
  sleep 0.1
done
node scripts/fixture-agent-policy.mjs fixture "$fixture_dir/repo" "$baseline" "$fixture_dir/project.json"
curl -fsS -X POST http://127.0.0.1:39124/v1/projects -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data-binary @"$fixture_dir/project.json" >/dev/null
curl -fsS -X POST http://127.0.0.1:39124/v1/projects/fixture/tasks -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data "{\"id\":\"work\",\"revision\":1,\"sourceCommit\":\"$baseline\",\"bootstrap\":true,\"definition\":{\"id\":\"work\",\"revision\":1,\"projectId\":\"fixture\",\"scope\":\"Create agent-result.txt containing agent-produced\",\"workloadKind\":\"bugfix\"}}" >/dev/null
curl -fsS -X POST http://127.0.0.1:39124/v1/providers -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"id":"deepseek","baseUrl":"http://127.0.0.1:39125","apiKey":"deepseek-fixture-key","enabled":true}' >/dev/null
curl -fsS -X POST http://127.0.0.1:39124/v1/models -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"id":"cheap-bugfix","providerId":"deepseek","modelSlug":"deepseek-flash","enabled":true,"capabilities":["coding","tool-use","structured-output"]}' >/dev/null
curl -fsS -X PUT http://127.0.0.1:39124/v1/projects/fixture/models/bugfix -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"modelId":"cheap-bugfix"}' >/dev/null
curl -fsS -X POST http://127.0.0.1:39124/v1/workers -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{}' >"$fixture_dir/worker.json"
worker_id="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).id)' "$fixture_dir/worker.json")"
worker_token="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).workerToken)' "$fixture_dir/worker.json")"
install -m 600 /dev/null "$fixture_dir/worker-token"
printf '%s\n' "$worker_token" > "$fixture_dir/worker-token"
timeout 180s env AP_CONTROL_PLANE_URL=http://127.0.0.1:39124 AP_WORKER_ID="$worker_id" AP_EXECUTION_PROFILE=disposable-fixture AP_WORKER_TOKEN_FILE="$fixture_dir/worker-token" "$fixture_dir/agent-worker" >"$fixture_dir/worker.log" 2>&1 &
worker_pid=$!
for _ in $(seq 1 100); do
  registered_capability="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT capabilities->>'runtime' FROM workers WHERE id='$worker_id'")"
  if [[ "$registered_capability" == "opencode" ]]; then break; fi
  sleep 0.1
done
if [[ "$registered_capability" != "opencode" ]]; then cat "$fixture_dir/worker.log" >&2; echo 'Worker did not register capabilities while pending' >&2; exit 1; fi
sleep 0.3
if ! kill -0 "$worker_pid" 2>/dev/null; then cat "$fixture_dir/worker.log" >&2; echo 'Pending worker exited instead of waiting for activation' >&2; exit 1; fi
pending_state="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT state FROM workers WHERE id='$worker_id'")"
pending_attempts="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT count(*) FROM attempts WHERE worker_id='$worker_id'")"
if [[ "$pending_state" != "pending" || "$pending_attempts" != "0" ]]; then echo "Worker was not waiting pending: state=$pending_state attempts=$pending_attempts" >&2; exit 1; fi
curl -fsS -X POST "http://127.0.0.1:39124/v1/workers/$worker_id/active" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{}' >/dev/null
wait "$worker_pid"
worker_pid=""
attempt_state="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT state FROM attempts LIMIT 1")"
if [[ "$attempt_state" != completed ]]; then cat "$fixture_dir/worker.log" >&2; echo "Worker attempt state $attempt_state" >&2; exit 1; fi
captured="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT coalesce(result->'captured'->>'executableVersion', result->>'executableVersion') FROM attempts LIMIT 1")"
if [[ "$captured" != 2.4.1 ]]; then cat "$fixture_dir/worker.log" >&2; echo "OpenCode version not captured: $captured" >&2; exit 1; fi
recorded_baseline="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT coalesce(result->'captured'->>'baselineCommit', result->>'baselineCommit') FROM attempts LIMIT 1")"
if [[ "$recorded_baseline" != "$baseline" ]]; then echo 'Exact baseline not captured' >&2; exit 1; fi
changed_files="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT coalesce(result->'captured'->'changedFiles', result->'changedFiles') FROM attempts LIMIT 1")"
if [[ "$changed_files" != *agent-result.txt* ]]; then cat "$fixture_dir/worker.log" >&2; echo "OpenCode did not edit the fixture: $changed_files" >&2; exit 1; fi
head_commit="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT result->>'headCommit' FROM attempts LIMIT 1")"
if [[ ! "$head_commit" =~ ^[0-9a-f]{40}$ ]]; then cat "$fixture_dir/worker.log" >&2; echo "Worker did not record a commit: $head_commit" >&2; exit 1; fi
if ! git -C "$fixture_dir/repo" cat-file -e "$head_commit^{commit}" 2>/dev/null; then echo 'Recorded worker commit is absent from the repository' >&2; exit 1; fi
if [[ "$(git -C "$fixture_dir/repo" show "$head_commit:agent-result.txt")" != agent-produced ]]; then echo 'Worker commit lacks the agent edit' >&2; exit 1; fi
if [[ "$(git -C "$fixture_dir/repo" show -s --format='%an <%ae>|%cn <%ce>' "$head_commit")" != 'Agent Platform Worker <agent-worker@localhost>|Agent Platform Worker <agent-worker@localhost>' ]]; then echo 'Worker commit identity mismatch' >&2; exit 1; fi
if [[ ! -s "$fixture_dir/upstream.calls" ]]; then echo 'DeepSeek mock received no request' >&2; exit 1; fi
if psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT result::text FROM attempts LIMIT 1" | rg -q 'deepseek-fixture-key'; then echo 'Provider credential leaked into result' >&2; exit 1; fi
for secret in "$worker_token" deepseek-fixture-key; do
  if rg -Fq "$secret" "$fixture_dir/worker.log" "$fixture_dir/control.log"; then echo 'Credential leaked into fixture log' >&2; exit 1; fi
  if psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT coalesce(string_agg(result::text, ''), '') FROM attempts" | rg -Fq "$secret"; then echo 'Credential leaked into attempt result' >&2; exit 1; fi
done
echo "DeepSeek-compatible worker fixture completed a project-flake OpenCode $captured turn, exact baseline and worker-produced commit $head_commit"
