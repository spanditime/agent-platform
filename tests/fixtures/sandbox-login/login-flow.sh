#!/usr/bin/env bash
# End-to-end fixture: a docker-sandbox worker reports that sbx requires Docker
# sign-in, the operator starts an interactive login via the API, the worker runs
# `sbx login` (fake device-code flow), streams the URL/code, and the requirement
# clears after authentication.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$repo_root"

fixture_dir="$(mktemp -d /tmp/agent-platform-sandbox-login.XXXXXX)"
mkdir -p "$fixture_dir/bin"
install -m 755 tests/fixtures/isolation/fake-sbx.sh "$fixture_dir/bin/sbx"
export PATH="$fixture_dir/bin:$PATH"
export AP_FAKE_SBX_STATE="$fixture_dir/sbx-state"
export AP_FAKE_SBX_LOGIN_WAIT_FILE="$fixture_dir/login-approved"
cleanup() {
  kill "${worker_pid:-}" "${control_pid:-}" 2>/dev/null || true
  wait "${worker_pid:-}" "${control_pid:-}" 2>/dev/null || true
  if [[ -f "$fixture_dir/data/postmaster.pid" ]]; then pg_ctl -D "$fixture_dir/data" -m immediate stop >/dev/null 2>&1 || true; fi
  rm -rf "$fixture_dir"
}
trap cleanup EXIT

initdb -D "$fixture_dir/data" --no-instructions --auth=trust >/dev/null
pg_ctl -D "$fixture_dir/data" -o "-c listen_addresses='' -c unix_socket_directories=$fixture_dir -p 55435" -l "$fixture_dir/server.log" start >/dev/null
for migration in migrations/*.up.sql; do psql -X -h "$fixture_dir" -p 55435 -d postgres -v ON_ERROR_STOP=1 -f "$migration" >/dev/null; done
go build -o "$fixture_dir/control-plane" ./cmd/control-plane
go build -o "$fixture_dir/agent-worker" ./cmd/agent-worker

export AP_DATABASE_URL="postgresql://localhost/postgres?host=$fixture_dir&port=55435"
export AP_LISTEN_ADDR=127.0.0.1:39126 AP_ADMIN_TOKEN=fixture-admin
export AP_CHATGPT_CREDENTIAL_KEY="$(head -c 32 /dev/urandom | base64 -w0)"
unset AP_INTEGRATION_TOKEN
"$fixture_dir/control-plane" >"$fixture_dir/control.log" 2>&1 & control_pid=$!
for _ in $(seq 1 50); do
  if curl -fsS http://127.0.0.1:39126/readyz >/dev/null 2>&1; then break; fi
  sleep 0.1
done
admin() { curl -fsS "$@" -H "Authorization: Bearer $AP_ADMIN_TOKEN"; }
api="http://127.0.0.1:39126"

revision="$(printf 'a%.0s' $(seq 1 40))"
node scripts/fixture-agent-policy.mjs fixture "https://example.invalid/fixture/repo" "$revision" "$fixture_dir/project.json"
admin -X POST "$api/v1/projects" -H 'Content-Type: application/json' --data-binary @"$fixture_dir/project.json" >/dev/null
admin -X POST "$api/v1/providers" -H 'Content-Type: application/json' --data '{"id":"fixture-provider","baseUrl":"https://api.example.invalid","apiKey":"fixture-provider-key","enabled":true}' >/dev/null
admin -X POST "$api/v1/models" -H 'Content-Type: application/json' --data '{"id":"fixture-model","providerId":"fixture-provider","modelSlug":"fixture","enabled":true,"capabilities":["coding","tool-use","structured-output"]}' >/dev/null
admin -X PUT "$api/v1/projects/fixture/models/development" -H 'Content-Type: application/json' --data '{"modelId":"fixture-model"}' >/dev/null

admin -X POST "$api/v1/workers" -H 'Content-Type: application/json' --data '{}' >"$fixture_dir/worker.json"
worker_id="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).id)' "$fixture_dir/worker.json")"
worker_token="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).workerToken)' "$fixture_dir/worker.json")"
install -m 600 /dev/null "$fixture_dir/worker-token"
printf '%s\n' "$worker_token" > "$fixture_dir/worker-token"

env AP_CONTROL_PLANE_URL="$api" AP_WORKER_ID="$worker_id" AP_EXECUTION_PROFILE=docker-sandbox AP_WORKER_TOKEN_FILE="$fixture_dir/worker-token" "$fixture_dir/agent-worker" >"$fixture_dir/worker.log" 2>&1 & worker_pid=$!

# Worker registers, probes sbx diagnose, reports login required while pending.
for _ in $(seq 1 100); do
  required="$(psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT sandbox_login_required FROM workers WHERE id='$worker_id'")"
  [[ "$required" == "t" ]] && break
  sleep 0.1
done
if [[ "${required:-}" != "t" ]]; then cat "$fixture_dir/worker.log" >&2; echo 'Worker did not report sbx login requirement' >&2; exit 1; fi

step_status() {
  admin "$api/v1/setup-status" | node -e 'let d="";process.stdin.on("data",c=>d+=c).on("end",()=>{const j=JSON.parse(d);const s=j.steps.find(x=>x.id==="sandbox-login");console.log((s?s.status:"missing")+"|"+(s?s.detail:""))})'
}
status_line="$(step_status)"
if [[ "$status_line" != action_required* || "$status_line" != *"sbx login"* ]]; then
  echo "setup-status did not notify operator of sbx login requirement: $status_line" >&2
  exit 1
fi

login_id="$(admin -X POST "$api/v1/workers/$worker_id/sandbox-login" -H 'Content-Type: application/json' --data '{}' | node -e 'let d="";process.stdin.on("data",c=>d+=c).on("end",()=>console.log(JSON.parse(d).login.id))')"
for _ in $(seq 1 150); do
  awaiting="$(admin "$api/v1/workers/$worker_id/sandbox-login" | node -e 'let d="";process.stdin.on("data",c=>d+=c).on("end",()=>{const j=JSON.parse(d);const l=j.login||{};if(l.status==="awaiting"&&l.userCode==="FAKE-CODE"&&String(l.loginUrl).includes("login.docker.com"))console.log("yes");else console.log(l.status||"none")})')"
  [[ "$awaiting" == "yes" ]] && break
  sleep 0.2
done
if [[ "$awaiting" != "yes" ]]; then cat "$fixture_dir/worker.log" >&2; echo "Worker did not stream interactive login device code/URL (last=$awaiting login=$login_id)" >&2; exit 1; fi

# Complete the device sign-in; the worker marks authenticated and clears health.
touch "$AP_FAKE_SBX_LOGIN_WAIT_FILE"
for _ in $(seq 1 100); do
  login_status="$(admin "$api/v1/workers/$worker_id/sandbox-login" | node -e 'let d="";process.stdin.on("data",c=>d+=c).on("end",()=>{const j=JSON.parse(d);console.log((j.login||{}).status||"none")})')"
  [[ "$login_status" == "authenticated" ]] && break
  sleep 0.2
done
if [[ "${login_status:-}" != "authenticated" ]]; then cat "$fixture_dir/worker.log" >&2; echo "Interactive login did not complete: $login_status" >&2; exit 1; fi
cleared="$(admin "$api/v1/workers/$worker_id" | node -e 'let d="";process.stdin.on("data",c=>d+=c).on("end",()=>console.log(JSON.parse(d).sandboxLoginRequired))')"
if [[ "$cleared" != "false" ]]; then echo "Worker sandboxLoginRequired did not clear: $cleared" >&2; exit 1; fi
status_line="$(step_status)"
if [[ "$status_line" != complete* ]]; then echo "sandbox-login setup step did not complete: $status_line" >&2; exit 1; fi

for log in "$fixture_dir/worker.log" "$fixture_dir/control.log"; do
  if rg -Fq "$worker_token" "$log"; then echo "Worker token leaked into $log" >&2; exit 1; fi
done
echo "Interactive sbx login fixture passed: worker reported login required, device code/URL streamed, requirement cleared"
