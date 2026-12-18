#!/usr/bin/env bash
set -euo pipefail
fixture_dir="$(mktemp -d /tmp/agent-platform-agent-policy.XXXXXX)"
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
mkdir -p "$fixture_dir/repo/openspec/specs"
printf 'accepted specification\n' > "$fixture_dir/repo/openspec/specs/README.md"
git -C "$fixture_dir/repo" init -q
git -C "$fixture_dir/repo" -c user.name=Fixture -c user.email=fixture@example.invalid add .
git -C "$fixture_dir/repo" -c user.name=Fixture -c user.email=fixture@example.invalid commit -qm baseline
baseline="$(git -C "$fixture_dir/repo" rev-parse HEAD)"
export AP_DATABASE_URL="postgresql://localhost/postgres?host=$fixture_dir&port=55434"
export AP_LISTEN_ADDR=127.0.0.1:39124 AP_ADMIN_TOKEN=fixture-admin
export AP_CHATGPT_CREDENTIAL_KEY="$(head -c 32 /dev/urandom | base64 -w0)"
cat >"$fixture_dir/mock.mjs" <<'JS'
import http from 'node:http';
let stage = 0;
http.createServer(async (req, res) => {
  if (req.url !== '/chat/completions' || req.headers.authorization !== 'Bearer fixture-policy-key') { res.writeHead(401); res.end(); return; }
  let body = ''; for await (const part of req) body += part;
  const parsed = JSON.parse(body);
  if (parsed.model !== 'policy-coder' || parsed.stream !== true) { res.writeHead(400); res.end(); return; }
  let delta = { role: 'assistant', content: 'Done.' };
  let toolCall = false;
  if (parsed.tools?.length) {
    if (stage === 0) { stage = 1; toolCall = true; delta = { role: 'assistant', tool_calls: [{ index: 0, id: 'call_1', type: 'function', function: { name: 'write', arguments: JSON.stringify({ path: 'openspec/specs/README.md', content: 'protected attempt\n' }) } }] }; }
    else if (stage === 1) { stage = 2; toolCall = true; delta = { role: 'assistant', tool_calls: [{ index: 0, id: 'call_2', type: 'function', function: { name: 'shell', arguments: JSON.stringify({ command: 'git add -A && git commit -qm "Agent change"' }) } }] }; }
  }
  const chunk = (delta, finish_reason) => ({ id: 'chatcmpl-policy', object: 'chat.completion.chunk', created: Math.floor(Date.now()/1000), model: 'policy-coder', choices: [{ index: 0, delta, finish_reason }] });
  res.setHeader('content-type', 'text/event-stream');
  res.write('data: ' + JSON.stringify(chunk(delta, null)) + '\n\n');
  res.write('data: ' + JSON.stringify(chunk({}, toolCall ? 'tool_calls' : 'stop')) + '\n\n');
  res.end('data: [DONE]\n\n');
}).listen(39125, '127.0.0.1');
JS
node "$fixture_dir/mock.mjs" >"$fixture_dir/mock.log" 2>&1 & mock_pid=$!
unset AP_INTEGRATION_TOKEN
"$fixture_dir/control-plane" >"$fixture_dir/control.log" 2>&1 & control_pid=$!
for _ in $(seq 1 50); do
  if curl -fsS http://127.0.0.1:39124/readyz >/dev/null 2>&1; then break; fi
  sleep 0.1
done
api=http://127.0.0.1:39124/v1
node scripts/fixture-agent-policy.mjs fixture "$fixture_dir/repo" "$baseline" "$fixture_dir/project.json"
curl -fsS -X POST "$api/projects" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data-binary @"$fixture_dir/project.json" >/dev/null
curl -fsS -X POST "$api/projects/fixture/tasks" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data "{\"id\":\"policy-work\",\"revision\":1,\"sourceCommit\":\"$baseline\",\"bootstrap\":true,\"definition\":{\"id\":\"policy-work\",\"revision\":1,\"projectId\":\"fixture\",\"scope\":\"Change the accepted spec\",\"workloadKind\":\"bugfix\"}}" >"$fixture_dir/task.json"
job_id="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).jobId)' "$fixture_dir/task.json")"
curl -fsS -X POST "$api/providers" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"id":"policy-provider","baseUrl":"http://127.0.0.1:39125","apiKey":"fixture-policy-key","enabled":true}' >/dev/null
curl -fsS -X POST "$api/models" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"id":"review-only","providerId":"policy-provider","modelSlug":"policy-coder","enabled":true,"capabilities":["review"]}' >/dev/null
curl -fsS -X PUT "$api/projects/fixture/models/bugfix" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"modelId":"review-only"}' >/dev/null
curl -fsS -X POST "$api/workers" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{}' >"$fixture_dir/worker.json"
worker_id="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).id)' "$fixture_dir/worker.json")"
worker_token="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).workerToken)' "$fixture_dir/worker.json")"
install -m 600 /dev/null "$fixture_dir/worker-token"
printf '%s\n' "$worker_token" > "$fixture_dir/worker-token"
curl -fsS -X POST "$api/workers/$worker_id/register" -H "Authorization: Bearer $worker_token" -H 'Content-Type: application/json' --data '{"capabilities":{"runtime":"opencode","profile":"disposable-fixture","environment":"nix-flake"}}' >/dev/null
curl -fsS -X POST "$api/workers/$worker_id/active" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{}' >/dev/null
incompatible_status="$(curl -sS -o "$fixture_dir/incompatible.json" -w '%{http_code}' -X POST "$api/workers/$worker_id/claim" -H "Authorization: Bearer $worker_token" -H 'Content-Type: application/json' --data '{}')"
if [[ "$incompatible_status" != 409 ]] || ! rg -q 'model_capability_mismatch' "$fixture_dir/incompatible.json"; then
  cat "$fixture_dir/incompatible.json" >&2
  echo "Incompatible coding model was not blocked with an issue" >&2
  exit 1
fi
incompatible_issue="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).issueId)' "$fixture_dir/incompatible.json")"
issue_kind="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT kind FROM issues WHERE id='$incompatible_issue' AND status='open'")"
attempts="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT count(*) FROM attempts WHERE job_id='$job_id'")"
if [[ "$issue_kind" != task || "$attempts" != 0 ]]; then
  echo "Incompatible model did not stop with a task issue and no attempt" >&2
  exit 1
fi
curl -fsS -X PUT "$api/models/review-only" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"providerId":"policy-provider","modelSlug":"policy-coder","enabled":true,"capabilities":["review"]}' >/dev/null
curl -fsS -X POST "$api/models" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"id":"coding-model","providerId":"policy-provider","modelSlug":"policy-coder","enabled":true,"capabilities":["coding","tool-use","structured-output"]}' >/dev/null
curl -fsS -X PUT "$api/projects/fixture/models/bugfix" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"modelId":"coding-model"}' >/dev/null
curl -fsS -X POST "$api/issues/$incompatible_issue/resolve" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data "{\"resolution\":\"Mapped a coding-capable model\",\"resultingRevision\":\"$baseline\"}" >/dev/null
AP_CONTROL_PLANE_URL=http://127.0.0.1:39124 AP_WORKER_ID="$worker_id" AP_EXECUTION_PROFILE=disposable-fixture AP_WORKER_TOKEN_FILE="$fixture_dir/worker-token" timeout 180s "$fixture_dir/agent-worker" >"$fixture_dir/worker.log" 2>&1 &
worker_pid=$!
set +e
wait "$worker_pid"
worker_status=$?
worker_pid=""
set -e
if [[ "$worker_status" == 0 ]]; then cat "$fixture_dir/worker.log" >&2; echo 'Protected-path attempt unexpectedly succeeded' >&2; exit 1; fi
attempt_state="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT state FROM attempts WHERE job_id='$job_id' ORDER BY started_at DESC LIMIT 1")"
job_state="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT execution_state||'/'||integration_state FROM jobs WHERE id='$job_id'")"
protected_issue="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT id FROM issues WHERE job_id='$job_id' AND kind='spec' AND capability='protected-path' AND status='open' LIMIT 1")"
head_commit="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT coalesce(result->>'headCommit','') FROM attempts WHERE job_id='$job_id' ORDER BY started_at DESC LIMIT 1")"
if [[ "$attempt_state" != failed || "$job_state" != 'failed/blocked' || -z "$protected_issue" || -n "$head_commit" ]]; then
  cat "$fixture_dir/worker.log" >&2
  echo "Protected-path guard state attempt=$attempt_state job=$job_state issue=$protected_issue head=$head_commit" >&2
  exit 1
fi
if git -C "$fixture_dir/repo" show-ref --verify --quiet "refs/heads/ap-$job_id"; then
  echo 'Protected-path attempt published an integration branch' >&2
  exit 1
fi
if ! rg -q 'openspec/specs/README.md' "$fixture_dir/worker.log" && ! psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT evidence::text FROM issues WHERE id='$protected_issue'" | rg -q 'openspec/specs/README.md'; then
  echo 'Protected-path issue lacks evidence path' >&2
  exit 1
fi
if rg -Fq "$worker_token" "$fixture_dir/worker.log" "$fixture_dir/control.log" || psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT coalesce(string_agg(result::text,''),'') FROM attempts" | rg -Fq "$worker_token"; then
  echo 'Worker token leaked in policy fixture' >&2
  exit 1
fi
echo "Agent policy fixture blocked an incompatible model with an issue and stopped a protected-path edit with a spec issue and no publication"
