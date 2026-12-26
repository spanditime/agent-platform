#!/usr/bin/env bash
# Validate the Nix-packaged control-plane and agent-worker binaries with
# systemd-module-like environment/state files against disposable PostgreSQL.
# Also verifies the minimal NixOS configuration builds (toplevel closure).
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

require() { command -v "$1" >/dev/null 2>&1 || { echo "error: required tool '$1' unavailable" >&2; exit 1; }; }
for tool in nix initdb pg_ctl psql curl node git; do require "$tool"; done

echo "-- building minimal NixOS toplevel and Nix packages --"
nix build path:.#nixosConfigurations.agent-platform-minimal.config.system.build.toplevel --no-link --print-out-paths >/dev/null
control_out="$(nix build path:.#control-plane --no-link --print-out-paths)"
worker_out="$(nix build path:.#agent-worker --no-link --print-out-paths)"
control_bin="$control_out/bin/agent-platform-control-plane"
worker_bin="$worker_out/bin/agent-platform-agent-worker"
[[ -x "$control_bin" && -x "$worker_bin" ]] || { echo "error: Nix-built binaries missing" >&2; exit 1; }

fixture_dir="$(mktemp -d /tmp/agent-platform-nixos-smoke.XXXXXX)"
cleanup() {
  kill "${worker_pid:-}" "${control_pid:-}" 2>/dev/null || true
  wait "${worker_pid:-}" "${control_pid:-}" 2>/dev/null || true
  if [[ -f "$fixture_dir/data/postmaster.pid" ]]; then pg_ctl -D "$fixture_dir/data" -m immediate stop >/dev/null 2>&1 || true; fi
  rm -rf "$fixture_dir"
}
trap cleanup EXIT

initdb -D "$fixture_dir/data" --no-instructions --auth=trust >/dev/null
pg_ctl -D "$fixture_dir/data" -o "-c listen_addresses='' -c unix_socket_directories=$fixture_dir -p 55437" -l "$fixture_dir/server.log" start >/dev/null
for migration in migrations/*.up.sql; do psql -X -h "$fixture_dir" -p 55437 -d postgres -v ON_ERROR_STOP=1 -f "$migration" >/dev/null; done

port="$(node -e 'const net=require("net");const s=net.createServer();s.listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')"
api="http://127.0.0.1:$port"
control_state="$fixture_dir/state/agent-platform-control-plane"
worker_state="$fixture_dir/state/agent-platform-agent-worker"
mkdir -p "$control_state" "$worker_state"
chmod 0700 "$control_state" "$worker_state"

admin_password="nixos-smoke-admin-password"
credential_key="$(head -c 32 /dev/urandom | base64 -w0)"
cat >"$fixture_dir/control-plane.env" <<EOF
AP_DATABASE_URL=postgresql://localhost/postgres?host=$fixture_dir&port=55437
AP_ADMIN_USER=admin
AP_ADMIN_PASSWORD=$admin_password
AP_CHATGPT_CREDENTIAL_KEY=$credential_key
EOF
chmod 0600 "$fixture_dir/control-plane.env"

# Run the Nix-built control plane as the module unit does (StateDirectory + environment file).
env STATE_DIRECTORY="$control_state" AP_LISTEN_ADDR="127.0.0.1:$port" \
  AP_DATABASE_URL="postgresql://localhost/postgres?host=$fixture_dir&port=55437" \
  AP_ADMIN_USER=admin AP_ADMIN_PASSWORD="$admin_password" AP_CHATGPT_CREDENTIAL_KEY="$credential_key" \
  "$control_bin" >"$fixture_dir/control.log" 2>&1 &
control_pid=$!
for _ in $(seq 1 100); do
  if curl -fsS "$api/readyz" >/dev/null 2>&1; then break; fi
  sleep 0.1
done
[[ "$(curl -fsS "$api/readyz")" == *'"status":"ready"'* ]] || { cat "$fixture_dir/control.log" >&2; echo "error: Nix-built control plane not ready" >&2; exit 1; }
curl -fsS "$api/v1/bootstrap/status" >/dev/null
signin="$(curl -fsS -c "$fixture_dir/cookies" -X POST "$api/v1/admin/sign-in" -H 'Content-Type: application/json' -d "{\"username\":\"admin\",\"password\":\"$admin_password\"}")"
csrf="$(node -e 'let d="";process.stdin.on("data",c=>d+=c).on("end",()=>console.log(JSON.parse(d).csrfToken||""))' <<<"$signin")"
[[ -n "$csrf" ]] || { echo "error: admin sign-in did not return CSRF token" >&2; exit 1; }
curl -fsS "$api/healthz" >/dev/null

# Create a worker through the admin console session and place the token where the module expects it.
curl -fsS -b "$fixture_dir/cookies" -X POST "$api/v1/workers" -H "X-CSRF-Token: $csrf" -H 'Content-Type: application/json' --data '{}' >"$fixture_dir/worker.json"
worker_id="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).id)' "$fixture_dir/worker.json")"
worker_token="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).workerToken)' "$fixture_dir/worker.json")"
printf '%s\n' "$worker_token" > "$worker_state/worker-token"
chmod 0600 "$worker_state/worker-token"
printf 'AP_WORKER_ID=%s\n' "$worker_id" > "$fixture_dir/worker.env"
chmod 0600 "$fixture_dir/worker.env"

# Run Nix-built worker as module unit: git/nix/sbx on PATH, private token file in StateDirectory.
sbx_dir="$(dirname "$(command -v sbx)")"
git_dir="$(dirname "$(command -v git)")"
nix_dir="$(dirname "$(command -v nix)")"
env STATE_DIRECTORY="$worker_state" HOME="$fixture_dir/worker-home" \
  AP_CONTROL_PLANE_URL="$api" AP_EXECUTION_PROFILE=docker-sandbox \
  AP_WORKER_TOKEN_FILE="$worker_state/worker-token" AP_WORKER_ID="$worker_id" \
  PATH="$git_dir:$nix_dir:$sbx_dir:$PATH" \
  "$worker_bin" >"$fixture_dir/worker.log" 2>&1 &
worker_pid=$!
for _ in $(seq 1 150); do
  cap="$(psql -X -A -t -h "$fixture_dir" -p 55437 -d postgres -c "SELECT capabilities->>'runtime' FROM workers WHERE id='$worker_id'" 2>/dev/null || true)"
  [[ "$cap" == "opencode" ]] && break
  sleep 0.1
done
[[ "${cap:-}" == "opencode" ]] || { cat "$fixture_dir/worker.log" >&2; echo "error: Nix-built worker did not register capabilities" >&2; exit 1; }
if ! kill -0 "$worker_pid" 2>/dev/null; then cat "$fixture_dir/worker.log" >&2; echo "error: Nix-built worker exited while pending" >&2; exit 1; fi
if rg -Fq "$worker_token" "$fixture_dir/worker.log" "$fixture_dir/control.log"; then echo "error: worker token leaked into logs" >&2; exit 1; fi
login_reported=""
for _ in $(seq 1 100); do
  login_reported="$(psql -X -A -t -h "$fixture_dir" -p 55437 -d postgres -c "SELECT sandbox_login_updated_at IS NOT NULL FROM workers WHERE id='$worker_id'" 2>/dev/null || true)"
  [[ "$login_reported" == "t" ]] && break
  sleep 0.1
done
[[ "$login_reported" == "t" ]] || { cat "$fixture_dir/worker.log" >&2; echo "error: worker did not report sandbox login health" >&2; exit 1; }

echo "NixOS module smoke passed: toplevel built; Nix-built control plane bootstrap/health and pending docker-sandbox worker registration with module-like env/state verified"
