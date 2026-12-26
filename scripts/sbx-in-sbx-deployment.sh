#!/usr/bin/env bash
# Reproducible sandbox-in-sandbox deployment validation harness (06e).
#
# Verifies the documented deployment shape: from inside a development sandbox
# with host-daemon forwarding, prove sibling microVM creation through the host
# sbx daemon, then run the full Forgejo/runner/control-plane/worker/mock stack
# with a small synthetic repository and the negative-path PostgreSQL suite.
#
# Prerequisites that cannot be met print an explicit SKIPPED reason and never
# claim a pass. Set AP_SBX_DEPLOYMENT_REQUIRE=1 (or pass --require) to turn a
# skip into a non-zero exit.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

require="${AP_SBX_DEPLOYMENT_REQUIRE:-0}"
check_only=false
for arg in "$@"; do
  case "$arg" in
    --check) check_only=true ;;
    --require) require=1 ;;
    *)
      echo "usage: $0 [--check] [--require]" >&2
      exit 2
      ;;
  esac
done

skip() {
  echo "SKIPPED (not run): $*" >&2
  if [[ "$require" == 1 ]]; then
    exit 3
  fi
  exit 0
}

missing=()
command -v sbx >/dev/null 2>&1 || missing+=("sbx CLI")
command -v docker >/dev/null 2>&1 || missing+=("docker CLI")
if command -v sbx >/dev/null 2>&1; then
  sbx daemon status 2>/dev/null | grep -q "running" || missing+=("host sbx daemon not running")
fi
if command -v docker >/dev/null 2>&1; then
  docker info >/dev/null 2>&1 || missing+=("Docker daemon unavailable")
  docker compose version >/dev/null 2>&1 || missing+=("Docker Compose unavailable")
fi
if ((${#missing[@]} > 0)); then
  skip "prerequisites missing: ${missing[*]}"
fi

# Probe sibling microVM creation capability without leaking credentials.
probe_name="ap-sbx-harness-probe-$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')"
probe_output=""
if ! probe_output="$(sbx create shell --name "$probe_name" 2>&1)"; then
  sbx rm "$probe_name" --force >/dev/null 2>&1 || true
  skip "sibling sandbox creation unavailable: $(printf '%s' "$probe_output" | head -n 1)"
fi
sbx rm "$probe_name" --force >/dev/null 2>&1 || {
  echo "FAIL: probe sandbox cleanup failed" >&2
  exit 1
}

echo "== sbx-in-sbx deployment validation =="
echo "sbx: $(sbx version 2>/dev/null | head -n 1)"
echo "docker: $(docker --version)"
echo "compose: $(docker compose version | head -n 1)"

if [[ "$check_only" == true ]]; then
  echo "prerequisites present; harness not run (--check)"
  exit 0
fi

echo "-- step 1: sbx interface (default-deny egress, sibling create/remove cleanup) --"
bash tests/fixtures/isolation/sbx-interface.sh

echo "-- step 2: full stack with Forgejo, runner, control plane, worker, mock inference and synthetic repo --"
bash tests/compose/run.sh --with-runner

echo "-- step 3: negative paths (stale token/fencing, missing/failed CI, protected paths, cleanup) --"
bash scripts/test-postgres.sh

echo "sandbox-in-sandbox deployment validation PASSED"
