#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

mode="merged"
with_compose=false
write_baseline=false
thresholds="scripts/coverage-thresholds.json"
for arg in "$@"; do
  case "$arg" in
    --unit) mode="unit" ;;
    --postgres) mode="postgres" ;;
    --merged) mode="merged" ;;
    --with-compose) with_compose=true ;;
    --write-baseline) write_baseline=true ;;
    --help|-h)
      echo "usage: $0 [--unit|--postgres|--merged] [--with-compose] [--write-baseline]"
      exit 0
      ;;
    *)
      echo "unknown argument: $arg" >&2
      exit 2
      ;;
  esac
done

work_dir="$(mktemp -d /tmp/agent-platform-coverage.XXXXXX)"
postgres_started=false
cleanup() {
  if [[ "$postgres_started" == true && -f "$work_dir/data/postmaster.pid" ]]; then
    pg_ctl -D "$work_dir/data" -m immediate stop >/dev/null 2>&1 || true
  fi
  rm -rf "$work_dir"
}
trap cleanup EXIT

profiles=()
if [[ "$mode" == "unit" || "$mode" == "merged" ]]; then
  echo "Running Go unit coverage..."
  go test ./... -count=1 -covermode=atomic -coverprofile="$work_dir/unit.out" >"$work_dir/unit.log"
  profiles+=(--profile "$work_dir/unit.out")
fi

if [[ "$mode" == "postgres" || "$mode" == "merged" ]]; then
  for required in initdb pg_ctl psql; do
    if ! command -v "$required" >/dev/null 2>&1; then
      echo "PostgreSQL tool $required is required for the $mode coverage suite" >&2
      exit 1
    fi
  done
  pg_port="$(node -e 'const s=require("net").createServer();s.listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')"
  initdb -D "$work_dir/data" --no-instructions --auth=trust >/dev/null
  pg_ctl -D "$work_dir/data" -o "-c listen_addresses='' -c unix_socket_directories=$work_dir -p $pg_port" -l "$work_dir/server.log" start >/dev/null
  postgres_started=true
  for migration in migrations/*.up.sql; do
    psql -X -h "$work_dir" -p "$pg_port" -d postgres -v ON_ERROR_STOP=1 -f "$migration" >/dev/null
  done
  echo "Running PostgreSQL integration coverage..."
  AP_TEST_DATABASE_URL="postgresql://localhost/postgres?host=$work_dir&port=$pg_port" \
    go test ./cmd/control-plane -run 'TestPostgres' -count=1 -covermode=atomic -coverprofile="$work_dir/postgres.out" >"$work_dir/postgres.log"
  profiles+=(--profile "$work_dir/postgres.out")
fi

compose_args=()
if [[ "$with_compose" == true ]]; then
  echo "Running Docker Compose probe suite with all profiles..."
  if bash tests/compose/run.sh --all; then
    printf '{"status":"passed","profiles":["core","vault","runner","n8n","agents"]}\n' >"$work_dir/compose-report.json"
  else
    printf '{"status":"failed","profiles":[],"reason":"compose probe suite failed"}\n' >"$work_dir/compose-report.json"
  fi
  compose_args=(--compose-report "$work_dir/compose-report.json")
else
  printf '{"status":"skipped","profiles":[],"reason":"Docker Compose suite not requested"}\n' >"$work_dir/compose-report.json"
  compose_args=(--compose-report "$work_dir/compose-report.json")
fi

check_args=(--suite "$mode" --thresholds "$thresholds" "${profiles[@]}" "${compose_args[@]}")
if [[ "$write_baseline" == true ]]; then
  check_args+=(--write-baseline)
fi
node scripts/check-coverage.mjs "${check_args[@]}"
