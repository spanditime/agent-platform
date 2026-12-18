#!/usr/bin/env bash
# Minimal operator deployment smoke for the manual side-by-side sbx setup.
# Creates a worker-shaped side-by-side sandbox through sbx/setup-sbx.sh, checks
# confinement and runtime/tool access, then starts a disposable PostgreSQL +
# control plane + pending agent worker on the host and cleans everything up.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"
setup_helper="$repo_root/sbx/setup-sbx.sh"
sandbox_name="ap-sbx-deploy-$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')"
workspace="$repo_root"
create_args=()
help=false

while [[ $# -gt 0 ]]; do
  case "$1" in
    --name) [[ $# -ge 2 ]] || { echo "--name requires a value" >&2; exit 2; }; sandbox_name="$2"; shift 2 ;;
    --workspace) [[ $# -ge 2 ]] || { echo "--workspace requires a value" >&2; exit 2; }; workspace="$2"; shift 2 ;;
    --image) [[ $# -ge 2 ]] || { echo "--image requires a value" >&2; exit 2; }; create_args+=(--image "$2"); shift 2 ;;
    --agent) [[ $# -ge 2 ]] || { echo "--agent requires a value" >&2; exit 2; }; create_args+=(--agent "$2"); shift 2 ;;
    --cpus) [[ $# -ge 2 ]] || { echo "--cpus requires a value" >&2; exit 2; }; create_args+=(--cpus "$2"); shift 2 ;;
    --memory) [[ $# -ge 2 ]] || { echo "--memory requires a value" >&2; exit 2; }; create_args+=(--memory "$2"); shift 2 ;;
    --egress) [[ $# -ge 2 ]] || { echo "--egress requires a value" >&2; exit 2; }; create_args+=(--egress "$2"); shift 2 ;;
    --read-only) [[ $# -ge 2 ]] || { echo "--read-only requires a value" >&2; exit 2; }; create_args+=(--read-only "$2"); shift 2 ;;
    --help|-h) help=true; shift ;;
    *) echo "unknown deployment-test option: $1" >&2; exit 2 ;;
  esac
done

if [[ "$help" == true ]]; then
  cat >&2 <<EOF
usage: $0 [--name NAME] [--workspace PATH] [--image IMAGE] [--agent AGENT] [--cpus N] [--memory SIZE] [--egress DEST]... [--read-only PATH]...
Creates the named side-by-side sandbox through sbx/setup-sbx.sh, verifies confinement/runtime access,
runs a disposable PostgreSQL/control-plane/pending-worker smoke on the host, then removes the sandbox.
EOF
  exit 0
fi

for tool in sbx curl node go initdb pg_ctl psql; do
  command -v "$tool" >/dev/null 2>&1 || { echo "error: required tool '$tool' is unavailable" >&2; exit 1; }
done

if ! sbx daemon status 2>/dev/null | grep -qi "running"; then
  echo "error: host sbx daemon is not running or unreachable" >&2
  exit 1
fi
if ! sbx policy ls 2>/dev/null | grep -q "default-deny-all"; then
  echo "error: default-deny-all network policy is missing" >&2
  exit 1
fi
if ! sbx policy ls --json 2>/dev/null | grep -q "host.docker.internal"; then
  echo "error: host-daemon egress policy is not enabled (host.docker.internal missing)" >&2
  exit 1
fi

fixture_dir="$(mktemp -d /tmp/agent-platform-sbx-deploy.XXXXXX)"
control_pid=""
worker_pid=""
cleanup() {
  set +e
  kill "${worker_pid:-}" "${control_pid:-}" 2>/dev/null
  wait "${worker_pid:-}" "${control_pid:-}" 2>/dev/null
  if [[ -f "$fixture_dir/pgdata/postmaster.pid" ]]; then
    pg_ctl -D "$fixture_dir/pgdata" -m immediate stop >/dev/null 2>&1
  fi
  "$setup_helper" remove --name "$sandbox_name" >/dev/null 2>&1
  rm -rf "$fixture_dir"
}
trap cleanup EXIT

echo "sbx preconditions: daemon running, default-deny-all present, host-daemon egress enabled"
echo "sbx version: $(sbx version 2>/dev/null)"

"$setup_helper" create --name "$sandbox_name" --workspace "$workspace" "${create_args[@]}" >/dev/null
echo "side-by-side sandbox '$sandbox_name' created and preflight passed"

probe=".ap-sbx-write-probe-$$"
if ! "$setup_helper" exec --name "$sandbox_name" --workdir "$workspace" -- sh -c 'printf ok > "$1"' _ "$probe" >/dev/null 2>&1; then
  echo "error: workspace write probe failed inside sandbox" >&2
  exit 1
fi
if [[ ! -f "$workspace/$probe" ]]; then
  echo "error: workspace write was not visible on the host" >&2
  exit 1
fi
rm -f "$workspace/$probe"

runtime_out="$("$setup_helper" exec --name "$sandbox_name" --workdir "$workspace" -- sh -c 'command -v opencode && opencode --version')"
echo "sandbox runtime: $(printf '%s' "$runtime_out" | tr '\n' ' ')"
echo "workspace read/write and host visibility verified"

# Disposable PostgreSQL + control plane + pending worker smoke on the host.
port="$(node -e 'const s=require("net").createServer();s.listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')"
pg_port="$(node -e 'const s=require("net").createServer();s.listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')"
initdb -D "$fixture_dir/pgdata" --no-instructions --auth=trust >/dev/null
pg_ctl -D "$fixture_dir/pgdata" -o "-c listen_addresses='' -c unix_socket_directories=$fixture_dir -p $pg_port" -l "$fixture_dir/postgres.log" start >/dev/null
for migration in "$repo_root"/migrations/*.up.sql; do
  psql -X -h "$fixture_dir" -p "$pg_port" -d postgres -v ON_ERROR_STOP=1 -f "$migration" >/dev/null
done
go build -o "$fixture_dir/control-plane" ./cmd/control-plane
go build -o "$fixture_dir/agent-worker" ./cmd/agent-worker
export AP_DATABASE_URL="postgresql://localhost/postgres?host=$fixture_dir&port=$pg_port"
export AP_LISTEN_ADDR="127.0.0.1:$port"
export AP_ADMIN_TOKEN=fixture-admin
export AP_CHATGPT_CREDENTIAL_KEY="$(head -c 32 /dev/urandom | base64 -w0)"
unset AP_INTEGRATION_TOKEN AP_FORGEJO_URL AP_FORGEJO_AUTHORIZATION AP_FORGEJO_AUTHORIZATION_FILE
"$fixture_dir/control-plane" >"$fixture_dir/control.log" 2>&1 &
control_pid=$!
ready=no
for _ in $(seq 1 100); do
  if curl -fsS "http://127.0.0.1:$port/readyz" >/dev/null 2>&1; then ready=yes; break; fi
  sleep 0.1
done
if [[ "$ready" != yes ]]; then
  cat "$fixture_dir/control.log" >&2
  echo "error: control plane did not become ready" >&2
  exit 1
fi
health="$(curl -fsS "http://127.0.0.1:$port/healthz")"
[[ "$health" == *'"status":"alive"'* ]] || { echo "error: unexpected liveness response: $health" >&2; exit 1; }
[[ "$(curl -fsS "http://127.0.0.1:$port/readyz")" == *'"status":"ready"'* ]] || { echo "error: unexpected readiness response" >&2; exit 1; }
curl -fsS -X POST "http://127.0.0.1:$port/v1/workers" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{}' >"$fixture_dir/worker.json"
worker_id="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).id)' "$fixture_dir/worker.json")"
worker_token="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).workerToken)' "$fixture_dir/worker.json")"
install -m 600 /dev/null "$fixture_dir/worker-token"
printf '%s\n' "$worker_token" >"$fixture_dir/worker-token"
# The control plane currently accepts only the disposable-fixture worker capability profile;
# docker-sandbox registration is recorded as a deployment blocker in the evidence note.
AP_CONTROL_PLANE_URL="http://127.0.0.1:$port" AP_WORKER_ID="$worker_id" AP_EXECUTION_PROFILE=disposable-fixture AP_WORKER_TOKEN_FILE="$fixture_dir/worker-token" "$fixture_dir/agent-worker" >"$fixture_dir/worker.log" 2>&1 &
worker_pid=$!
registered_capability=""
for _ in $(seq 1 100); do
  registered_capability="$(psql -X -A -t -h "$fixture_dir" -p "$pg_port" -d postgres -c "SELECT capabilities->>'runtime' FROM workers WHERE id='$worker_id'" 2>/dev/null || true)"
  if [[ "$registered_capability" == "opencode" ]]; then break; fi
  sleep 0.1
done
registered_capability="$(psql -X -A -t -h "$fixture_dir" -p "$pg_port" -d postgres -c "SELECT capabilities->>'runtime' FROM workers WHERE id='$worker_id'")"
if [[ "$registered_capability" != "opencode" ]]; then
  cat "$fixture_dir/worker.log" >&2
  echo "error: pending worker did not register its capabilities" >&2
  exit 1
fi
if ! kill -0 "$worker_pid" 2>/dev/null; then
  cat "$fixture_dir/worker.log" >&2
  echo "error: pending worker exited instead of waiting for activation" >&2
  exit 1
fi
if grep -Fq "$worker_token" "$fixture_dir/control.log" "$fixture_dir/worker.log"; then
  echo "error: worker token leaked into logs" >&2
  exit 1
fi
echo "host deployment smoke: PostgreSQL migrations, control plane /healthz /readyz, and pending worker registration verified (disposable-fixture capability profile; docker-sandbox registration is currently rejected by the control plane and recorded as a blocker)"
echo "side-by-side deployment smoke completed; cleaning up"
