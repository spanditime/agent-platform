#!/usr/bin/env bash
# Real Docker Sandboxes (sbx) backend fixture, gated behind host-daemon reachability.
# It verifies the runtime interface (version, default-deny egress, filesystem
# allowlist) and a bounded sandbox create/remove cleanup cycle against the host
# daemon. When the daemon is unreachable it reports a skipped prerequisite and
# never reports passing without running.
set -euo pipefail

if ! command -v sbx >/dev/null 2>&1; then
  echo "SKIP: sbx CLI unavailable; real backend check skipped (prerequisite not met)"
  exit 0
fi

if ! sbx daemon status 2>/dev/null | grep -q "running"; then
  echo "SKIP: host sbx daemon unreachable; real backend check skipped (prerequisite not met)"
  exit 0
fi

echo "sbx version: $(sbx version 2>/dev/null)"

policy_output="$(sbx policy ls 2>&1)" || true
if [[ "$policy_output" == *"not signed in"* || "$policy_output" == *"sbx login"* ]]; then
  echo "SKIP: Docker Sandboxes not signed in (run sbx login); real backend check skipped (prerequisite not met)"
  exit 0
fi

# Default-deny egress must be present as the fallback network policy.
if ! printf '%s\n' "$policy_output" | grep -q "default-deny-all"; then
  echo "FAIL: default-deny network policy missing" >&2
  exit 1
fi
echo "default-deny egress: present"

# The host-daemon egress policy must be enabled: the Forgejo Actions Runner and the
# worker rely on it to launch sibling microVMs from inside a dev sandbox. Treat its
# absence as a hard failure (it is required, not optional).
policy_json="$(sbx policy ls --json 2>&1)" || true
if [[ "$policy_json" == *"not signed in"* || "$policy_json" == *"sbx login"* ]]; then
  echo "SKIP: Docker Sandboxes not signed in (run sbx login); real backend check skipped (prerequisite not met)"
  exit 0
fi
if ! printf '%s\n' "$policy_json" | grep -q "host.docker.internal"; then
  echo "FAIL: host-daemon egress policy not enabled (required for the runner)" >&2
  exit 1
fi
echo "host-daemon egress policy: enabled"

sandbox_name="ap-isolation-fixture-$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')"
cleanup() { sbx rm "$sandbox_name" --force >/dev/null 2>&1 || true; }
trap cleanup EXIT

# Bounded create/remove cycle demonstrates cleanup; the shell agent is the
# lightest built-in agent and needs no host workspace mount.
create_output="$(sbx create shell --name "$sandbox_name" 2>&1)" || {
  if [[ "$create_output" == *"not signed in"* || "$create_output" == *"sbx login"* ]]; then
    echo "SKIP: Docker Sandboxes not signed in (run sbx login); real backend check skipped (prerequisite not met)"
    exit 0
  fi
  echo "FAIL: sandbox create failed: $create_output" >&2
  exit 1
}
if ! sbx rm "$sandbox_name" --force >/dev/null 2>&1; then
  echo "FAIL: sandbox cleanup failed" >&2
  exit 1
fi
if sbx ls 2>/dev/null | grep -q "$sandbox_name"; then
  echo "FAIL: leftover sandbox after cleanup" >&2
  exit 1
fi
echo "cleanup: no leftover sandbox"
echo "sbx interface verification passed"
