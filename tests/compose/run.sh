#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
compose_file="$repo_root/tests/compose/compose.yaml"

if ! command -v docker >/dev/null 2>&1; then
  echo "Docker is required for validate:compose but was not found" >&2
  exit 1
fi
if ! docker info >/dev/null 2>&1; then
  echo "Docker daemon is unavailable; cannot run validate:compose" >&2
  exit 1
fi
if ! docker compose version >/dev/null 2>&1; then
  echo "Docker Compose is required for validate:compose but was not found" >&2
  exit 1
fi

run_vault=false
run_runner=false
run_n8n=false
run_agents=false
for arg in "$@"; do
  case "$arg" in
    --with-vault) run_vault=true ;;
    --with-runner) run_runner=true ;;
    --with-n8n) run_n8n=true ;;
    --with-agents) run_agents=true ;;
    --all) run_vault=true; run_runner=true; run_n8n=true; run_agents=true ;;
    *)
      echo "usage: $0 [--all] [--with-vault] [--with-runner] [--with-n8n] [--with-agents]" >&2
      exit 2
      ;;
  esac
done
if [[ "${COMPOSE_OPTIONAL_PROFILES:-}" == "all" ]]; then
  run_vault=true; run_runner=true; run_n8n=true; run_agents=true
fi

project="${COMPOSE_PROJECT_NAME:-agent-platform-compose-$$}"
state_dir="$(mktemp -d /tmp/agent-platform-compose-state.XXXXXX)"
mkdir -p "$state_dir/results"
chmod 0777 "$state_dir" "$state_dir/results"
export COMPOSE_PROJECT_NAME="$project"
export COMPOSE_STATE_DIR="$state_dir"
compose=(docker compose -f "$compose_file" -p "$project")
failed=0

cleanup() {
  status=$?
  set +e
  if [ "$status" -ne 0 ] || [ "$failed" -ne 0 ]; then
    log_dir="${COMPOSE_LOG_DIR:-/tmp/agent-platform-compose-logs-$project}"
    mkdir -p "$log_dir"
    "${compose[@]}" ps >"$log_dir/ps.txt" 2>&1
    "${compose[@]}" --profile vault --profile runner --profile n8n --profile agents logs --no-color >"$log_dir/logs.txt" 2>&1
    sed -i \
      -e 's/compose-secret-value-initial-not-for-logs/[REDACTED]/g' \
      -e 's/compose-secret-value-rotated-not-for-logs/[REDACTED]/g' \
      -e 's/compose-temp-secret-value-not-for-logs/[REDACTED]/g' \
      -e 's/compose-vault-secret-value-[123]/[REDACTED]/g' \
      -e 's/compose-test-password-123/[REDACTED]/g' \
      -e 's/compose-fixture-admin/[REDACTED]/g' \
      -e 's/compose-admin-password-123/[REDACTED]/g' \
      -e 's/compose-forgejo-secret-not-production/[REDACTED]/g' \
      -e 's/compose-webhook-secret-test/[REDACTED]/g' \
      -e 's/compose-vault-token/[REDACTED]/g' \
      "$log_dir/logs.txt"
    echo "Compose probe failed; sanitized logs saved to $log_dir" >&2
  fi
  "${compose[@]}" --profile vault --profile runner --profile n8n --profile agents down -v --remove-orphans >/dev/null 2>&1
  rm -rf "$state_dir"
  exit "$status"
}
trap cleanup EXIT

echo "Starting compose core stack (project $project)"
"${compose[@]}" up -d --wait --wait-timeout 120 --no-deps postgres forgejo
"${compose[@]}" run --rm --no-deps migrate
"${compose[@]}" run --rm --no-deps forgejo-seed
"${compose[@]}" up -d --wait --wait-timeout 120 --no-deps control-plane
"${compose[@]}" up -d --wait --wait-timeout 120 --no-deps mock-inference
"${compose[@]}" up -d --no-deps probe-worker
"${compose[@]}" run --rm --no-deps probe

if [[ "$run_vault" == true ]]; then
  echo "Running optional vault profile"
  "${compose[@]}" --profile vault run --rm --no-deps migrate-vault
  "${compose[@]}" --profile vault up -d --wait --wait-timeout 120 --no-deps control-plane-vault
  "${compose[@]}" --profile vault up -d --wait --wait-timeout 120 --no-deps vault
  "${compose[@]}" --profile vault up -d --wait --wait-timeout 120 --no-deps mock-inference-vault
  "${compose[@]}" --profile vault run --rm --no-deps probe-vault
else
  echo "Optional profile vault skipped (enable with --with-vault)"
fi
if [[ "$run_runner" == true ]]; then
  echo "Running optional runner profile"
  "${compose[@]}" --profile runner run --rm --no-deps runner-seed
  "${compose[@]}" --profile runner up -d --no-deps forgejo-runner
  # probe-runner polls Forgejo for the workflow status with a bounded timeout, so
  # no fixed startup delay is needed here.
  "${compose[@]}" --profile runner run --rm --no-deps probe-runner
else
  echo "Optional profile runner skipped (enable with --with-runner)"
fi
if [[ "$run_n8n" == true ]]; then
  echo "Running optional n8n profile"
  "${compose[@]}" --profile n8n up -d --wait --wait-timeout 120 --no-deps n8n
  "${compose[@]}" --profile n8n run --rm --no-deps probe-n8n
else
  echo "Optional profile n8n skipped (enable with --with-n8n)"
fi
if [[ "$run_agents" == true ]]; then
  echo "Running optional agents startup smoke profile"
  set +e
  env_output="$("${compose[@]}" --profile agents run --rm --no-deps environment-worker 2>&1)"
  env_status=$?
  set -e
  if [[ "$env_status" != 78 || "$env_output" != *'environment worker unavailable'* ]]; then
    echo "Environment worker placeholder startup did not match expected exit 78: status=$env_status output=$env_output" >&2
    exit 1
  fi
  "${compose[@]}" --profile agents run --rm --no-deps --entrypoint /bin/sh agent-worker -c 'test -x /agent-worker' >/dev/null
  echo "Optional profile agents smoke passed"
else
  echo "Optional profile agents skipped (enable with --with-agents)"
fi

if "${compose[@]}" logs --no-color 2>&1 | grep -Eq 'compose-secret-value-(initial|rotated)-not-for-logs|compose-temp-secret-value-not-for-logs|compose-vault-secret-value-[123]'; then
  echo "Secret value leaked into compose logs" >&2
  failed=1
  exit 1
fi
echo "Compose probe suite passed (project $project)"
