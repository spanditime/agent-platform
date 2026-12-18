#!/usr/bin/env bash
# Real-provider dogfooding validation: drives the real opencode agent against
# the live DeepSeek API through the control-plane loopback inference proxy.
#
# Unlike test-deepseek-worker-fixture.sh (hermetic mock), this script requires
# external credentials and network egress, and is NOT part of validate:integration.
# It reads a temporary local test.env (git-ignored) for the DeepSeek key.
#
#   cp test.env.example test.env   # then set AP_DEEPSEEK_API_KEY
#   bash scripts/test-real-deepseek-worker.sh
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

# Load temporary credentials (git-ignored). Never echo the key.
if [[ ! -f test.env ]]; then
  echo 'test.env not found: create it from the header in test.env with a real AP_DEEPSEEK_API_KEY' >&2
  exit 2
fi
set -a
# shellcheck disable=SC1091
source ./test.env
set +a

: "${AP_DEEPSEEK_API_KEY:?AP_DEEPSEEK_API_KEY must be set in test.env}"
AP_DEEPSEEK_BASE_URL="${AP_DEEPSEEK_BASE_URL:-https://api.deepseek.com}"
AP_DEEPSEEK_MODEL="${AP_DEEPSEEK_MODEL:-deepseek-flash}"
AP_OPENCODE_REASONING_EFFORT="${AP_OPENCODE_REASONING_EFFORT:-low}"

if [[ "${#AP_DEEPSEEK_API_KEY}" -lt 8 ]]; then
  echo 'AP_DEEPSEEK_API_KEY looks too short to be a real key' >&2
  exit 2
fi

fixture_dir="$(mktemp -d /tmp/agent-platform-real-deepseek.XXXXXX)"
mkdir -p "$fixture_dir/bin"
install -m 755 tests/fixtures/isolation/fake-sbx.sh "$fixture_dir/bin/sbx"
export PATH="$fixture_dir/bin:$PATH"
export AP_FAKE_SBX_STATE="$fixture_dir/sbx-state"
cleanup() {
  kill "${control_pid:-}" "${worker_pid:-}" 2>/dev/null || true
  wait "${control_pid:-}" "${worker_pid:-}" 2>/dev/null || true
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
unset AP_INTEGRATION_TOKEN
"$fixture_dir/control-plane" >"$fixture_dir/control.log" 2>&1 & control_pid=$!
for _ in $(seq 1 50); do
  if curl -fsS http://127.0.0.1:39124/readyz >/dev/null 2>&1; then break; fi
  sleep 0.1
done

node scripts/fixture-agent-policy.mjs fixture "$fixture_dir/repo" "$baseline" "$fixture_dir/project.json"
curl -fsS -X POST http://127.0.0.1:39124/v1/projects -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data-binary @"$fixture_dir/project.json" >/dev/null
curl -fsS -X POST http://127.0.0.1:39124/v1/projects/fixture/tasks -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data "{\"id\":\"work\",\"revision\":1,\"sourceCommit\":\"$baseline\",\"bootstrap\":true,\"definition\":{\"id\":\"work\",\"revision\":1,\"projectId\":\"fixture\",\"scope\":\"Create agent-result.txt containing the exact line agent-produced, then stage and commit the change with git so the working tree is clean.\",\"workloadKind\":\"bugfix\"}}" >/dev/null

# Register the live DeepSeek provider with the temporary key (never echoed).
curl -fsS -X POST http://127.0.0.1:39124/v1/providers -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' \
  --data "$(printf '{"id":"deepseek","baseUrl":"%s","apiKey":"%s","enabled":true}' "$AP_DEEPSEEK_BASE_URL" "$AP_DEEPSEEK_API_KEY")" >/dev/null
curl -fsS -X POST http://127.0.0.1:39124/v1/models -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' \
  --data "$(printf '{"id":"cheap-bugfix","providerId":"deepseek","modelSlug":"%s","enabled":true,"capabilities":["coding","tool-use","structured-output"]}' "$AP_DEEPSEEK_MODEL")" >/dev/null
curl -fsS -X PUT http://127.0.0.1:39124/v1/projects/fixture/models/bugfix -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"modelId":"cheap-bugfix"}' >/dev/null

curl -fsS -X POST http://127.0.0.1:39124/v1/workers -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{}' >"$fixture_dir/worker.json"
worker_id="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).id)' "$fixture_dir/worker.json")"
worker_token="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).workerToken)' "$fixture_dir/worker.json")"
install -m 600 /dev/null "$fixture_dir/worker-token"
printf '%s\n' "$worker_token" > "$fixture_dir/worker-token"

# Real model inference can take minutes; allow a generous bound.
timeout 300s env AP_CONTROL_PLANE_URL=http://127.0.0.1:39124 AP_WORKER_ID="$worker_id" AP_EXECUTION_PROFILE=disposable-fixture AP_WORKER_TOKEN_FILE="$fixture_dir/worker-token" AP_OPENCODE_REASONING_EFFORT="$AP_OPENCODE_REASONING_EFFORT" "$fixture_dir/agent-worker" >"$fixture_dir/worker.log" 2>&1 &
worker_pid=$!
for _ in $(seq 1 100); do
  registered_capability="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT capabilities->>'runtime' FROM workers WHERE id='$worker_id'")"
  if [[ "$registered_capability" == "opencode" ]]; then break; fi
  sleep 0.1
done
if [[ "$registered_capability" != "opencode" ]]; then cat "$fixture_dir/worker.log" >&2; echo 'Worker did not register capabilities while pending' >&2; exit 1; fi
sleep 0.3
if ! kill -0 "$worker_pid" 2>/dev/null; then cat "$fixture_dir/worker.log" >&2; echo 'Pending worker exited instead of waiting for activation' >&2; exit 1; fi
curl -fsS -X POST "http://127.0.0.1:39124/v1/workers/$worker_id/active" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{}' >/dev/null
set +e
wait "$worker_pid"
worker_status=$?
set -e
worker_pid=""

attempt_state="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT state FROM attempts LIMIT 1")"
if [[ "$attempt_state" != completed || "$worker_status" != 0 ]]; then
  echo "worker exit status: $worker_status" >&2
  echo "attempt state: ${attempt_state:-<none>}" >&2
  echo "attempt result: $(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT result::text FROM attempts LIMIT 1" | sed "s|$AP_DEEPSEEK_API_KEY|[REDACTED]|g")" >&2
  tail -40 "$fixture_dir/worker.log" 2>/dev/null | sed "s|$AP_DEEPSEEK_API_KEY|[REDACTED]|g" >&2
  exit 1
fi
changed_files="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT coalesce(result->'captured'->'changedFiles', result->'changedFiles') FROM attempts LIMIT 1")"
if [[ "$changed_files" != *agent-result.txt* ]]; then
  cat "$fixture_dir/worker.log" >&2
  echo "Real DeepSeek agent did not produce agent-result.txt: $changed_files" >&2
  exit 1
fi
head_commit="$(psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT result->>'headCommit' FROM attempts LIMIT 1")"
if [[ ! "$head_commit" =~ ^[0-9a-f]{40}$ ]]; then cat "$fixture_dir/worker.log" >&2; echo "Worker did not record a commit: $head_commit" >&2; exit 1; fi
if ! git -C "$fixture_dir/repo" cat-file -e "$head_commit^{commit}" 2>/dev/null; then echo 'Recorded worker commit is absent from the repository' >&2; exit 1; fi

# The temporary key must never leak into logs, results or audit.
if rg -Fq "$AP_DEEPSEEK_API_KEY" "$fixture_dir/worker.log" "$fixture_dir/control.log"; then echo 'DeepSeek key leaked into fixture log' >&2; exit 1; fi
if psql -X -A -t -h "$fixture_dir" -p 55434 -d postgres -c "SELECT coalesce(string_agg(result::text, ''), '') FROM attempts" | rg -Fq "$AP_DEEPSEEK_API_KEY"; then echo 'DeepSeek key leaked into attempt result' >&2; exit 1; fi
for secret in "$worker_token"; do
  if rg -Fq "$secret" "$fixture_dir/worker.log" "$fixture_dir/control.log"; then echo 'Credential leaked into fixture log' >&2; exit 1; fi
done

echo "Real DeepSeek worker attempt completed against ${AP_DEEPSEEK_BASE_URL} (${AP_DEEPSEEK_MODEL}): head $head_commit, files: $changed_files"
