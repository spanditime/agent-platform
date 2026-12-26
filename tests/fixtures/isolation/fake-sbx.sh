#!/usr/bin/env bash
# Deterministic sbx CLI shim for fixtures that exercise the worker launch path
# without a host sandbox daemon. It records sandbox names and runs exec locally;
# the real backend is verified separately by tests/fixtures/isolation/sbx-interface.sh.
set -euo pipefail
state_dir="${AP_FAKE_SBX_STATE:-${TMPDIR:-/tmp}/ap-fake-sbx-state}"
mkdir -p "$state_dir"
sandboxes="$state_dir/sandboxes"
touch "$sandboxes"

if [[ "${1:-}" == "--no-input" ]]; then shift; fi
cmd="${1:-}"
shift || true
case "$cmd" in
  version)
    echo "sbx version v0.54.0 fake"
    ;;
  diagnose)
    if [[ -f "$state_dir/authenticated" ]]; then
      echo '{"version":"1.1","checks":[{"id":"authentication","name":"Authentication","status":"pass","message":"signed in","detail":"","hint":""}]}'
    else
      echo '{"version":"1.1","checks":[{"id":"authentication","name":"Authentication","status":"fail","message":"not signed in","detail":"","hint":"Run: sbx login"}]}'
    fi
    ;;
  login)
    echo "By logging in, you agree to our Subscription Service Agreement."
    echo "Your one-time device confirmation code is: FAKE-CODE"
    echo "Open this URL to sign in: https://login.docker.com/activate?user_code=FAKE-CODE"
    echo "Waiting for authentication..."
    if [[ "${AP_FAKE_SBX_LOGIN_FAIL:-0}" == "1" ]]; then
      echo "error: auth login failed: fake"
      exit 1
    fi
    if [[ -n "${AP_FAKE_SBX_LOGIN_WAIT_FILE:-}" ]]; then
      for _ in $(seq 1 300); do
        [[ -f "$AP_FAKE_SBX_LOGIN_WAIT_FILE" ]] && break
        sleep 0.2
      done
      if [[ ! -f "$AP_FAKE_SBX_LOGIN_WAIT_FILE" ]]; then
        echo "error: auth login timed out"
        exit 1
      fi
    fi
    mkdir -p "$state_dir"
    touch "$state_dir/authenticated"
    echo "Logged in."
    ;;
  daemon)
    shift || true
    echo "Status: running"
    ;;
  create)
    name=""
    while [[ $# -gt 0 ]]; do
      case "$1" in
        --name) name="$2"; shift 2 ;;
        --cpus|--memory|--template|--pull|--profile) shift 2 ;;
        --no-progress|--clone) shift ;;
        --) shift; break ;;
        -*) shift ;;
        *) shift ;;
      esac
    done
    [[ -n "$name" ]] && echo "$name" >>"$sandboxes"
    ;;
  policy)
    sub="${1:-}"
    case "$sub" in
      ls)
        echo "POLICY SOURCE APPLIES TO SUMMARY"
        echo "default-deny-all local all network: deny when no rule decides"
        ;;
      allow|deny|rm|check)
        ;;
      *) ;;
    esac
    ;;
  exec)
    workdir=""
    env_args=()
    while [[ $# -gt 0 ]]; do
      case "$1" in
        -w|--workdir) workdir="$2"; shift 2 ;;
        -e|--env) env_args+=("$2"); shift 2 ;;
        -i|--interactive|-t|--tty|-u|--user|--env-file)
          case "$1" in -e|--env|-u|--user|--env-file) shift 2 ;; *) shift ;; esac ;;
        --) shift; break ;;
        -*) shift ;;
        *) break ;;
      esac
    done
    sandbox="${1:-}"; shift || true
    if [[ "${1:-}" == "--" ]]; then shift; fi
    if ! grep -Fxq "$sandbox" "$sandboxes"; then
      echo "sandbox not found: $sandbox" >&2
      exit 125
    fi
    if [[ -n "$workdir" ]]; then cd "$workdir"; fi
    if [[ ${#env_args[@]} -gt 0 ]]; then
      exec env "${env_args[@]}" "$@"
    fi
    exec "$@"
    ;;
  stop)
    name="${1:-}"
    if [[ -f "$sandboxes" ]]; then
      grep -Fxv "$name" "$sandboxes" >"$sandboxes.tmp" || true
      mv "$sandboxes.tmp" "$sandboxes"
    fi
    ;;
  rm)
    for name in "$@"; do
      case "$name" in --force|-f|--all) continue ;; esac
      if [[ -f "$sandboxes" ]]; then
        grep -Fxv "$name" "$sandboxes" >"$sandboxes.tmp" || true
        mv "$sandboxes.tmp" "$sandboxes"
      fi
    done
    ;;
  ls)
    if [[ " $* " == *" -q "* ]]; then
      cat "$sandboxes"
    else
      cat "$sandboxes"
    fi
    ;;
  prune)
    : >"$sandboxes"
    ;;
  *)
    ;;
esac
