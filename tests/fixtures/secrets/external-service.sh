#!/usr/bin/env bash
set -euo pipefail
fixture_dir="$(mktemp -d /tmp/agent-platform-secret-fixture.XXXXXX)"
mkdir -p "$fixture_dir/bin"
install -m 755 tests/fixtures/isolation/fake-sbx.sh "$fixture_dir/bin/sbx"
export PATH="$fixture_dir/bin:$PATH"
export AP_FAKE_SBX_STATE="$fixture_dir/sbx-state"
control_port="$(node -e 'const net=require("net");const s=net.createServer();s.listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')"
mock_port="$(node -e 'const net=require("net");const s=net.createServer();s.listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')"
secret_value="external-api-secret-$(od -An -N12 -tx1 /dev/urandom | tr -d ' \n')"
cleanup() {
  kill "${control_pid:-}" "${mock_pid:-}" "${worker_pid:-}" 2>/dev/null || true
  wait "${control_pid:-}" "${mock_pid:-}" "${worker_pid:-}" 2>/dev/null || true
  if [[ -f "$fixture_dir/data/postmaster.pid" ]]; then pg_ctl -D "$fixture_dir/data" -m immediate stop >/dev/null 2>&1 || true; fi
  rm -rf "$fixture_dir"
}
trap cleanup EXIT
initdb -D "$fixture_dir/data" --no-instructions --auth=trust >/dev/null
pg_ctl -D "$fixture_dir/data" -o "-c listen_addresses='' -c unix_socket_directories=$fixture_dir -p 55435" -l "$fixture_dir/server.log" start >/dev/null
for migration in migrations/*.up.sql; do psql -X -h "$fixture_dir" -p 55435 -d postgres -v ON_ERROR_STOP=1 -f "$migration" >/dev/null; done
go build -o "$fixture_dir/control-plane" ./cmd/control-plane
go build -o "$fixture_dir/agent-worker" ./cmd/agent-worker
mkdir "$fixture_dir/repo" "$fixture_dir/mock"
cp templates/managed-project/flake.nix templates/managed-project/flake.lock templates/managed-project/project.yaml "$fixture_dir/repo/"
git -C "$fixture_dir/repo" init -q
git -C "$fixture_dir/repo" -c user.name=Fixture -c user.email=fixture@example.invalid add .
git -C "$fixture_dir/repo" -c user.name=Fixture -c user.email=fixture@example.invalid commit -qm baseline
baseline="$(git -C "$fixture_dir/repo" rev-parse HEAD)"
cat >"$fixture_dir/mock.mjs" <<JS
import http from 'node:http';
import fs from 'node:fs';
let calls=0, stage=0;
const root = process.argv[2];
http.createServer(async (req, res) => {
  if (req.method !== 'POST' || req.headers.authorization !== 'Bearer fixture-secret-provider-key') {
    res.writeHead(401); res.end(); return;
  }
  let body=''; for await (const part of req) body += part;
  const parsed = JSON.parse(body);
  if (parsed.model !== 'secret-coder' || parsed.stream !== true) { res.writeHead(400); res.end(); return; }
  fs.writeFileSync(root + '/request-' + (++calls) + '.json', JSON.stringify({ model: parsed.model, messages: parsed.messages }));
  let delta = { role: 'assistant', content: 'Done.' };
  let toolCall = false;
  if (parsed.tools?.length) {
    if (stage === 0) { stage = 1; toolCall = true; delta = { role: 'assistant', tool_calls: [{ index: 0, id: 'call_1', type: 'function', function: { name: 'write', arguments: JSON.stringify({ path: 'agent-result.txt', content: 'agent-produced\n' }) } }] }; }
    else if (stage === 1) { stage = 2; toolCall = true; delta = { role: 'assistant', tool_calls: [{ index: 0, id: 'call_2', type: 'function', function: { name: 'shell', arguments: JSON.stringify({ command: 'git add -A && git commit -qm "Agent change"' }) } }] }; }
  }
  const chunk = (d, finish) => ({ id: 'chatcmpl-secret-' + calls, object: 'chat.completion.chunk', created: Math.floor(Date.now()/1000), model: 'secret-coder', choices: [{ index: 0, delta: d, finish_reason: finish }] });
  res.setHeader('content-type', 'text/event-stream');
  res.write('data: ' + JSON.stringify(chunk(delta, null)) + '\n\n');
  res.write('data: ' + JSON.stringify(chunk({}, toolCall ? 'tool_calls' : 'stop')) + '\n\n');
  res.end('data: [DONE]\n\n');
}).listen(Number(process.argv[3]), '127.0.0.1');
JS
node "$fixture_dir/mock.mjs" "$fixture_dir/mock" "$mock_port" >"$fixture_dir/mock.log" 2>&1 & mock_pid=$!
export AP_DATABASE_URL="postgresql://localhost/postgres?host=$fixture_dir&port=55435"
export AP_LISTEN_ADDR="127.0.0.1:$control_port" AP_ADMIN_TOKEN=fixture-admin
export AP_CHATGPT_CREDENTIAL_KEY="$(head -c 32 /dev/urandom | base64 -w0)"
unset AP_INTEGRATION_TOKEN AP_FORGEJO_URL AP_FORGEJO_AUTHORIZATION AP_FORGEJO_AUTHORIZATION_FILE
"$fixture_dir/control-plane" >"$fixture_dir/control.log" 2>&1 & control_pid=$!
for _ in $(seq 1 50); do if curl -fsS "http://127.0.0.1:$control_port/readyz" >/dev/null 2>&1; then break; fi; sleep 0.1; done
api="http://127.0.0.1:$control_port/v1"
node scripts/fixture-agent-policy.mjs fixture "$fixture_dir/repo" "$baseline" "$fixture_dir/project.json"
curl -fsS -X POST "$api/projects" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data-binary @"$fixture_dir/project.json" >/dev/null
node - "$fixture_dir/secret-create.json" "$secret_value" <<'NODE'
const fs = require('fs');
fs.writeFileSync(process.argv[2], JSON.stringify({ name: 'external-api', environment: 'default', value: process.argv[3] }));
NODE
curl -fsS -X POST "$api/projects/fixture/secrets" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data-binary @"$fixture_dir/secret-create.json" >"$fixture_dir/secret-created.json"
if rg -Fq "$secret_value" "$fixture_dir/secret-created.json"; then echo 'Secret create response leaked plaintext' >&2; exit 1; fi
node - "$fixture_dir/task.json" "$baseline" <<'NODE'
const fs = require('fs');
const command = [
  '/bin/sh',
  '-c',
  'case "$AP_SECRET_FILE_EXTERNAL_API" in "$PWD"/*) exit 7;; esac; cat "$AP_SECRET_FILE_EXTERNAL_API"; printf "\\n"; printf "stderr-secret:" >&2; cat "$AP_SECRET_FILE_EXTERNAL_API" >&2',
];
fs.writeFileSync(process.argv[2], JSON.stringify({
  id: 'secret-work', revision: 1, sourceCommit: process.argv[3], bootstrap: true,
  definition: {
    id: 'secret-work', revision: 1, projectId: 'fixture', workloadKind: 'development',
    scope: 'Create agent-result.txt',
    testSteps: [{ name: 'external-service', command, secretRefs: ['external-api'] }],
  },
}));
NODE
curl -fsS -X POST "$api/projects/fixture/tasks" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data-binary @"$fixture_dir/task.json" >"$fixture_dir/task-response.json"
job_id="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).jobId)' "$fixture_dir/task-response.json")"
curl -fsS -X POST "$api/providers" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data "{\"id\":\"secret-provider\",\"baseUrl\":\"http://127.0.0.1:$mock_port\",\"apiKey\":\"fixture-secret-provider-key\",\"enabled\":true}" >/dev/null
curl -fsS -X POST "$api/models" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"id":"secret-model","providerId":"secret-provider","modelSlug":"secret-coder","enabled":true,"capabilities":["coding","tool-use","structured-output"]}' >/dev/null
curl -fsS -X PUT "$api/projects/fixture/models/development" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"modelId":"secret-model"}' >/dev/null
curl -fsS -X POST "$api/workers" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{}' >"$fixture_dir/worker.json"
worker_id="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).id)' "$fixture_dir/worker.json")"
worker_token="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).workerToken)' "$fixture_dir/worker.json")"
install -m 600 /dev/null "$fixture_dir/worker-token"
printf '%s\n' "$worker_token" > "$fixture_dir/worker-token"
curl -fsS -X POST "$api/workers/$worker_id/register" -H "Authorization: Bearer $worker_token" -H 'Content-Type: application/json' --data '{"capabilities":{"runtime":"opencode","profile":"disposable-fixture","environment":"nix-flake"}}' >/dev/null
curl -fsS -X POST "$api/workers/$worker_id/active" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{}' >/dev/null
set +e
AP_CONTROL_PLANE_URL="http://127.0.0.1:$control_port" AP_WORKER_ID="$worker_id" AP_EXECUTION_PROFILE=disposable-fixture AP_WORKER_TOKEN_FILE="$fixture_dir/worker-token" timeout 180s "$fixture_dir/agent-worker" >"$fixture_dir/worker.log" 2>&1
worker_status=$?
set -e
if [[ "$worker_status" != 0 ]]; then cat "$fixture_dir/worker.log" >&2; echo "Secret fixture worker failed with status $worker_status" >&2; exit 1; fi
attempt_state="$(psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT state FROM attempts WHERE job_id='$job_id' ORDER BY started_at DESC LIMIT 1")"
result_text="$(psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT result::text FROM attempts WHERE job_id='$job_id' ORDER BY started_at DESC LIMIT 1")"
if [[ "$attempt_state" != completed || "$result_text" != *'[REDACTED]'* || "$result_text" != *'testSteps'* ]]; then
  cat "$fixture_dir/worker.log" >&2
  echo "Secret fixture result was not redacted: state=$attempt_state result=$result_text" >&2
  exit 1
fi
grant_status="$(psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT string_agg(status, ',') FROM (SELECT CASE WHEN used_at IS NOT NULL THEN 'used' ELSE 'active' END AS status FROM secret_grants) g")"
if [[ "$grant_status" != "used" ]]; then echo "Secret grant was not redeemed exactly once: $grant_status" >&2; exit 1; fi
if psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT encode(ciphertext,'escape') FROM secret_versions" | rg -Fq "$secret_value"; then
  echo 'Secret value stored in plaintext' >&2; exit 1
fi
for check_file in "$fixture_dir/worker.log" "$fixture_dir/control.log" "$fixture_dir"/request-*.json; do
  if [[ -f "$check_file" ]] && rg -Fq "$secret_value" "$check_file"; then echo "Secret leaked into $check_file" >&2; exit 1; fi
done
audit_text="$(psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT coalesce(string_agg(secret_name||'|'||action||'|'||target||'|'||outcome, ''), '') FROM secret_audit")"
if [[ "$audit_text" != *"grant.issue"* || "$audit_text" != *"grant.use"* || "$audit_text" == *"$secret_value"* ]]; then
  echo "Secret audit missing grant actions or leaked value: $audit_text" >&2; exit 1
fi
echo "Secret fixture verified: approved test step redeemed a short-lived grant once, printed the value, and the worker result/transcript/workspace logs/result and audit stored only [REDACTED] without the secret"
