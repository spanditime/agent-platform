#!/usr/bin/env bash
# Exercises the worker-owned OpenCode session: the agent commits a failing
# revision, the in-sandbox pre-commit check rejects it, the worker resumes the
# same session with the failure, and the agent fixes it in a new commit that is
# then published to the attempt branch.
set -euo pipefail
fixture_dir="$(mktemp -d /tmp/agent-platform-session.XXXXXX)"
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
pg_ctl -D "$fixture_dir/data" -o "-c listen_addresses='' -c unix_socket_directories=$fixture_dir -p 55436" -l "$fixture_dir/server.log" start >/dev/null
for migration in migrations/*.up.sql; do psql -X -h "$fixture_dir" -p 55436 -d postgres -v ON_ERROR_STOP=1 -f "$migration" >/dev/null; done
go build -o "$fixture_dir/control-plane" ./cmd/control-plane
go build -o "$fixture_dir/agent-worker" ./cmd/agent-worker
mkdir "$fixture_dir/repo"
cp templates/managed-project/flake.nix templates/managed-project/flake.lock templates/managed-project/project.yaml "$fixture_dir/repo/"
node - "$fixture_dir/repo/project.yaml" <<'NODE'
const fs = require('fs');
const file = process.argv[2];
let text = fs.readFileSync(file, 'utf8');
text = text.replace('  preCommit:\n    - [git, diff, --check]\n', '  preCommit:\n    - ["/bin/sh", "-c", "test \\"$(cat agent-result.txt)\\" = fixed"]\n');
text = text.replace('  maxFixAttempts: 3\n', '  maxFixAttempts: 2\n');
fs.writeFileSync(file, text);
NODE
git -C "$fixture_dir/repo" init -q -b main
git -C "$fixture_dir/repo" -c user.name=Fixture -c user.email=fixture@example.invalid add .
git -C "$fixture_dir/repo" -c user.name=Fixture -c user.email=fixture@example.invalid commit -qm baseline
baseline="$(git -C "$fixture_dir/repo" rev-parse HEAD)"
export AP_DATABASE_URL="postgresql://localhost/postgres?host=$fixture_dir&port=55436"
export AP_LISTEN_ADDR=127.0.0.1:39126 AP_ADMIN_TOKEN=fixture-admin
export AP_CHATGPT_CREDENTIAL_KEY="$(head -c 32 /dev/urandom | base64 -w0)"
unset AP_INTEGRATION_TOKEN AP_FORGEJO_URL AP_FORGEJO_AUTHORIZATION AP_FORGEJO_AUTHORIZATION_FILE
cat >"$fixture_dir/mock.mjs" <<'JS'
import http from 'node:http';
import fs from 'node:fs';
let phase = 'broken';
let stage = 0;
let calls = 0;
http.createServer(async (req, res) => {
  if (req.url !== '/chat/completions' || req.headers.authorization !== 'Bearer session-fixture-key') { res.writeHead(401); res.end(); return; }
  let body = ''; for await (const part of req) body += part;
  const parsed = JSON.parse(body);
  if (parsed.model !== 'session-coder' || parsed.stream !== true) { res.writeHead(400); res.end(); return; }
  calls++;
  fs.appendFileSync(process.argv[2], JSON.stringify({ call: calls, phase, stage, messageCount: parsed.messages?.length ?? 0 }) + '\n');
  let delta = { role: 'assistant', content: 'Done.' };
  let toolCall = false;
  if (parsed.tools?.length) {
    if (stage === 0) {
      stage = 1; toolCall = true;
      delta = { role: 'assistant', tool_calls: [{ index: 0, id: 'call_write_' + calls, type: 'function', function: { name: 'write', arguments: JSON.stringify({ path: 'agent-result.txt', content: phase === 'broken' ? 'broken\n' : 'fixed\n' }) } }] };
    } else if (stage === 1) {
      stage = 2; toolCall = true;
      delta = { role: 'assistant', tool_calls: [{ index: 0, id: 'call_shell_' + calls, type: 'function', function: { name: 'shell', arguments: JSON.stringify({ command: 'git add -A && git commit -qm "Agent ' + phase + ' change"' }) } }] };
    } else {
      stage = 0;
      if (phase === 'broken') { phase = 'fixed'; }
    }
  }
  const chunk = (delta, finish_reason) => ({ id: 'chatcmpl-session-' + calls, object: 'chat.completion.chunk', created: Math.floor(Date.now() / 1000), model: 'session-coder', choices: [{ index: 0, delta, finish_reason }] });
  res.setHeader('content-type', 'text/event-stream');
  res.write('data: ' + JSON.stringify(chunk(delta, null)) + '\n\n');
  res.write('data: ' + JSON.stringify(chunk({}, toolCall ? 'tool_calls' : 'stop')) + '\n\n');
  res.end('data: [DONE]\n\n');
}).listen(39127, '127.0.0.1');
JS
node "$fixture_dir/mock.mjs" "$fixture_dir/calls.jsonl" >"$fixture_dir/mock.log" 2>&1 & mock_pid=$!
"$fixture_dir/control-plane" >"$fixture_dir/control.log" 2>&1 & control_pid=$!
for _ in $(seq 1 50); do if curl -fsS http://127.0.0.1:39126/readyz >/dev/null 2>&1; then break; fi; sleep 0.1; done
api="http://127.0.0.1:39126/v1"
node scripts/fixture-agent-policy.mjs fixture "$fixture_dir/repo" "$baseline" "$fixture_dir/project.json"
curl -fsS -X POST "$api/projects" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data-binary @"$fixture_dir/project.json" >/dev/null
curl -fsS -X POST "$api/projects/fixture/tasks" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data "{\"id\":\"session-work\",\"revision\":1,\"sourceCommit\":\"$baseline\",\"bootstrap\":true,\"definition\":{\"id\":\"session-work\",\"revision\":1,\"projectId\":\"fixture\",\"scope\":\"Create agent-result.txt with fixed content\",\"workloadKind\":\"development\"}}" >"$fixture_dir/task.json"
job_id="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).jobId)' "$fixture_dir/task.json")"
curl -fsS -X POST "$api/providers" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"id":"session-provider","baseUrl":"http://127.0.0.1:39127","apiKey":"session-fixture-key","enabled":true}' >/dev/null
curl -fsS -X POST "$api/models" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"id":"session-model","providerId":"session-provider","modelSlug":"session-coder","enabled":true,"capabilities":["coding","tool-use","structured-output"]}' >/dev/null
curl -fsS -X PUT "$api/projects/fixture/models/development" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"modelId":"session-model"}' >/dev/null
curl -fsS -X POST "$api/workers" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{}' >"$fixture_dir/worker.json"
worker_id="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).id)' "$fixture_dir/worker.json")"
worker_token="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).workerToken)' "$fixture_dir/worker.json")"
install -m 600 /dev/null "$fixture_dir/worker-token"
printf '%s\n' "$worker_token" > "$fixture_dir/worker-token"
curl -fsS -X POST "$api/workers/$worker_id/register" -H "Authorization: Bearer $worker_token" -H 'Content-Type: application/json' --data '{"capabilities":{"runtime":"opencode","profile":"disposable-fixture","environment":"nix-flake"}}' >/dev/null
curl -fsS -X POST "$api/workers/$worker_id/active" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{}' >/dev/null
AP_CONTROL_PLANE_URL="http://127.0.0.1:39126" AP_WORKER_ID="$worker_id" AP_EXECUTION_PROFILE=disposable-fixture AP_WORKER_TOKEN_FILE="$fixture_dir/worker-token" timeout 180s "$fixture_dir/agent-worker" >"$fixture_dir/worker.log" 2>&1
attempt_state="$(psql -X -A -t -h "$fixture_dir" -p 55436 -d postgres -c "SELECT state FROM attempts WHERE job_id='$job_id'")"
if [[ "$attempt_state" != completed ]]; then cat "$fixture_dir/worker.log" "$fixture_dir/control.log" >&2; echo "Session fixture attempt state=$attempt_state" >&2; exit 1; fi
result_text="$(psql -X -A -t -h "$fixture_dir" -p 55436 -d postgres -c "SELECT result::text FROM attempts WHERE job_id='$job_id'")"
node - "$result_text" "$job_id" <<'NODE'
const result = JSON.parse(process.argv[2]);
const jobId = process.argv[3];
if (result.fixAttempts !== 1) { console.error('expected one fix attempt', result.fixAttempts); process.exit(1); }
if (result.sessionState !== 'completed') { console.error('session not completed', result.sessionState); process.exit(1); }
if (!result.sessionId) { console.error('session id missing'); process.exit(1); }
if (result.published !== true || result.branch !== 'ap-' + jobId) { console.error('publication missing', result.branch); process.exit(1); }
if (!Array.isArray(result.preCommit) || result.preCommit[0]?.exitStatus !== 0) { console.error('final pre-commit check not passing', result.preCommit); process.exit(1); }
NODE
head_commit="$(psql -X -A -t -h "$fixture_dir" -p 55436 -d postgres -c "SELECT result->>'headCommit' FROM attempts WHERE job_id='$job_id'")"
git -C "$fixture_dir/repo" show-ref --verify --quiet "refs/heads/ap-$job_id"
if [[ "$(git -C "$fixture_dir/repo" show "refs/heads/ap-$job_id:agent-result.txt")" != fixed ]]; then echo 'Session fixture branch lacks fixed content' >&2; exit 1; fi
if [[ "$(git -C "$fixture_dir/repo" rev-parse "refs/heads/ap-$job_id")" != "$head_commit" ]]; then echo 'Session fixture published head mismatch' >&2; exit 1; fi
if [[ "$(git -C "$fixture_dir/repo" rev-parse main)" != "$baseline" ]]; then echo 'Session fixture changed stable main' >&2; exit 1; fi
if [[ "$(grep -c '"phase":"fixed"' "$fixture_dir/calls.jsonl")" -lt 3 ]]; then echo 'Session fixture did not run a resumed fix turn' >&2; cat "$fixture_dir/calls.jsonl" >&2; exit 1; fi
if psql -X -A -t -h "$fixture_dir" -p 55436 -d postgres -c "SELECT result::text FROM attempts" | rg -Fq "$worker_token"; then echo 'Worker token leaked in session fixture result' >&2; exit 1; fi
echo "Session fixture verified: pre-commit failure returned to the same OpenCode session, agent fixed in a new commit, worker published $head_commit to ap-$job_id"
