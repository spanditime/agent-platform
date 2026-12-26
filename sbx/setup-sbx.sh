#!/usr/bin/env bash
# Local development helper: store a DeepSeek custom sbx secret and launch the
# interactive OpenCode sandbox, or manage worker-shaped side-by-side sandboxes
# through the Docker Sandboxes CLI/host daemon.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
kit_dir="$repo_root/sbx/opencode-deepseek"
sandbox_name="${SBX_NAME:-agent-platform-deepseek}"
deepseek_model="${DEEPSEEK_MODEL:-deepseek-flash}"
nix_direnv_kit="${NIX_DIRENV_KIT_REF:-docker.io/matthisk/nix-direnv-kit:0.2.0}"
default_local_cache="http://host.docker.internal:8080"
nix_direnv_local_cache="${NIX_DIRENV_KIT_LOCAL_CACHE-$default_local_cache}"
update_key=false
sbx_stop_grace="${SBX_STOP_GRACE:-30}"
sbx_cleanup_grace="${SBX_CLEANUP_GRACE:-5}"

log() { printf '%s\n' "$*" >&2; }
die() { log "error: $*"; exit 1; }

usage() {
  cat >&2 <<EOF
usage:
  $0 [--update-key]                 launch/reuse the interactive OpenCode sandbox
  $0 create [options]               create a worker-shaped side-by-side sandbox
  $0 inspect [options]              inspect a side-by-side sandbox
  $0 exec [options] -- COMMAND...   run a command in a side-by-side sandbox
  $0 stop [options]                 stop a side-by-side sandbox (bounded)
  $0 remove|rm [options]            stop and remove a side-by-side sandbox
  $0 deployment-test [options]      run the manual side-by-side deployment smoke

Side-by-side options:
  --name NAME                       sandbox name (default: SBX_NAME or agent-platform-side-by-side)
  --workspace PATH                  primary writable workspace (default: repo root or SBX_WORKSPACE)
  --kit KIT                         base sandbox kit reference (default: project.yaml execution.sandbox.kit)
  --mixin KIT                       additional mixin kit reference (repeatable; profile kits are included)
  --cpus N                          CPU limit (default: project.yaml execution.sandbox.resourceLimits.cpu)
  --memory SIZE                     memory limit (default: project.yaml execution.sandbox.resourceLimits.memory)
  --egress HOST[:PORT]              sandbox-scoped network allow rule (repeatable)
  --read-only PATH                  optional read-only mount (repeatable; AP_SANDBOX_READONLY also accepted)
  --workdir PATH                    working directory for exec

Host-daemon forwarding for side-by-side sandboxes uses SBX_DAEMON when set; see sbx/README.md.
EOF
}

require_sbx() {
  command -v sbx >/dev/null 2>&1 || die "sbx is required: install Docker Sandboxes first."
  if ! sbx daemon status 2>/dev/null | grep -qi "running"; then
    die "host sbx daemon is not running or unreachable; run 'sbx daemon status' (or set SBX_DAEMON and see sbx/README.md)"
  fi
}

# The development sandbox receives the static sbx CLI binary and the host
# sandboxd socket/config mounts so `sbx` works inside the sandbox against the
# host daemon (creating sibling microVMs rather than nesting sandboxes).
sbx_cli_mounts() {
  local sbx_path sbx_real sbx_exec
  sbx_path="$(command -v sbx || true)"
  if [[ -n "$sbx_path" ]]; then
    sbx_real="$(readlink -f "$sbx_path" 2>/dev/null || printf '%s' "$sbx_path")"
    if [[ -f "$(dirname "$sbx_real")/.sbx-wrapped" ]]; then
      sbx_exec="$(dirname "$sbx_real")/.sbx-wrapped"
    else
      sbx_exec="$sbx_real"
    fi
    if [[ -f "$sbx_exec" ]]; then
      printf '%s\n' "$sbx_exec:/usr/local/libexec/sbx:ro"
    fi
  fi
  if [[ -d "$HOME/.local/state/sandboxes/sandboxes" ]]; then
    printf '%s\n' "$HOME/.local/state/sandboxes/sandboxes:/home/agent/.local/state/sandboxes/sandboxes"
  fi
  if [[ -f "$HOME/.docker/.token_seed" ]]; then
    printf '%s\n' "$HOME/.docker/.token_seed:/home/agent/.docker/.token_seed:ro"
  fi
  if [[ -d "$HOME/.config/sandboxes" ]]; then
    printf '%s\n' "$HOME/.config/sandboxes:/home/agent/.config/sandboxes"
  fi
  if [[ -d "$HOME/.config/com.docker.sandboxes" ]]; then
    printf '%s\n' "$HOME/.config/com.docker.sandboxes:/home/agent/.config/com.docker.sandboxes"
  fi
}

# Profile defaults mirror project.yaml execution.sandbox. When yq is available
# (for example inside the repository devShell), read the manifest instead so the
# manual sandbox shape tracks the worker-resolved profile.
profile_backend="docker-sandboxes"
profile_kit="docker.io/sbx/opencode@sha256:3352ff419c8c808cc8735b18eedf51daa107fb4f20821c3bc2e84106a26d942c"
profile_kits="docker.io/matthisk/nix-direnv-kit@sha256:c5865d25e0d0f3ab949b15da8eb7d81a2ddc7852beed3dff8212ce94e795491e"
profile_cpus="2"
profile_memory="4Gi"
profile_timeout="30m"
profile_writable="workspace agent-home tmp"

load_profile() {
  local manifest="$repo_root/project.yaml"
  [[ -f "$manifest" ]] || return 0
  command -v yq >/dev/null 2>&1 || return 0
  local backend kit kits cpus memory timeout writable
  backend="$(yq -r '.execution.sandbox.backend // ""' "$manifest" 2>/dev/null || true)"
  kit="$(yq -r '.execution.sandbox.kit // ""' "$manifest" 2>/dev/null || true)"
  kits="$(yq -r '.execution.sandbox.kits // [] | join(" ")' "$manifest" 2>/dev/null || true)"
  cpus="$(yq -r '.execution.sandbox.resourceLimits.cpu // ""' "$manifest" 2>/dev/null || true)"
  memory="$(yq -r '.execution.sandbox.resourceLimits.memory // ""' "$manifest" 2>/dev/null || true)"
  timeout="$(yq -r '.execution.sandbox.resourceLimits.timeout // ""' "$manifest" 2>/dev/null || true)"
  writable="$(yq -r '.execution.sandbox.writableAllowlist // [] | join(" ")' "$manifest" 2>/dev/null || true)"
  [[ "$kits" == "null" ]] && kits=""
  [[ "$writable" == "null" ]] && writable=""
  [[ -n "$backend" ]] && profile_backend="$backend"
  [[ -n "$kit" ]] && profile_kit="$kit"
  [[ -n "$kits" ]] && profile_kits="$kits"
  [[ -n "$cpus" ]] && profile_cpus="$cpus"
  [[ -n "$memory" ]] && profile_memory="$memory"
  [[ -n "$timeout" ]] && profile_timeout="$timeout"
  [[ -n "$writable" ]] && profile_writable="$writable"
}

normalize_memory() {
  local raw="${1,,}" digits
  case "$raw" in
    *gi) raw="${raw%gi}g" ;;
    *mi) raw="${raw%mi}m" ;;
    *g|*m|*k) ;;
    *)
      digits="$raw"
      if [[ -n "$digits" ]]; then
        raw="${raw}g"
      fi
      ;;
  esac
  printf '%s\n' "$raw"
}

has_writable_label() {
  local wanted="$1" label
  for label in $profile_writable; do
    [[ "$label" == "$wanted" ]] && return 0
  done
  return 1
}

read_only_roots() {
  local explicit="$1"
  if [[ -n "$explicit" ]]; then
    printf '%s\n' "$explicit" | tr ':' '\n'
    return 0
  fi
  if [[ -n "${AP_SANDBOX_READONLY:-}" ]]; then
    printf '%s\n' "$AP_SANDBOX_READONLY" | tr ':' '\n'
  fi
}

# Local path used for mkdir/cleanup, and host-visible path passed to sbx mounts.
# Inside the development sandbox with host-daemon forwarding, /tmp is local to
# the sandbox; point SBX_STATE_DIR at a sandbox path mapped to a host directory
# and SBX_STATE_HOST_DIR at the corresponding host path.
sandbox_local_state_dir() {
  local name="$1"
  printf '%s/%s\n' "${SBX_STATE_DIR:-${TMPDIR:-/tmp}/agent-platform-manual-sbx}" "$name"
}

sandbox_state_dir() {
  local name="$1"
  printf '%s/%s\n' "${SBX_STATE_HOST_DIR:-${SBX_STATE_DIR:-${TMPDIR:-/tmp}/agent-platform-manual-sbx}}" "$name"
}

cleanup_state_dir() {
  local name="$1"
  local state_dir
  state_dir="$(sandbox_local_state_dir "$name")"
  if [[ -n "$name" && "$state_dir" == *"/$name" ]]; then
    rm -rf "$state_dir"
  fi
}

cleanup_sandbox() {
  local name="$1"
  timeout "$sbx_cleanup_grace" sbx --no-input stop "$name" >/dev/null 2>&1 || true
  timeout 10 sbx --no-input rm "$name" --force >/dev/null 2>&1 || true
  cleanup_state_dir "$name"
}

preflight_sandbox() {
  local name="$1" workspace="$2" ro_roots="$3" state_in_workspace="${4:-false}"
  if ! sbx policy ls 2>/dev/null | grep -q "default-deny-all"; then
    die "preflight failed: default-deny-all network policy is missing"
  fi
  local probe="ap-probe-$$-$RANDOM"
  if sbx --no-input exec -w "$workspace" "$name" -- sh -c "printf x > /etc/$probe" >/dev/null 2>&1; then
    cleanup_sandbox "$name"
    die "preflight failed: write outside workspace was permitted"
  fi
  local outside_local outside_host
  if [[ "$state_in_workspace" == true ]]; then
    # In-sandbox host-daemon forwarding has no host-visible temp outside the
    # workspace, so the state dir lives under the workspace. Verify a host path
    # outside the workspace is still not readable from the sibling sandbox.
    outside_host="$(dirname "$workspace")/.ap-sbx-outside-$probe"
    if sbx --no-input exec -w "$workspace" "$name" -- sh -c 'test -r "$1"' _ "$outside_host" >/dev/null 2>&1; then
      cleanup_sandbox "$name"
      die "preflight failed: read outside the mounted workspace was permitted"
    fi
  else
    outside_local="$(sandbox_local_state_dir "$name")/$probe-outside"
    outside_host="$(sandbox_state_dir "$name")/$probe-outside"
    mkdir -p "$(dirname "$outside_local")"
    printf 'host-only\n' >"$outside_local"
    if sbx --no-input exec -w "$workspace" "$name" -- sh -c 'test -r "$1"' _ "$outside_host" >/dev/null 2>&1; then
      rm -f "$outside_local"
      cleanup_sandbox "$name"
      die "preflight failed: read outside the mounted workspace was permitted"
    fi
    rm -f "$outside_local"
  fi
  while IFS= read -r root; do
    [[ -n "$root" ]] || continue
    if sbx --no-input exec -w "$workspace" "$name" -- sh -c 'printf x > "$1"' _ "$root/$probe" >/dev/null 2>&1; then
      cleanup_sandbox "$name"
      die "preflight failed: read-only root '$root' was writable"
    fi
  done <<<"$ro_roots"
  log "preflight: default-deny present, outside writes/reads denied, read-only roots preserved"
}

cmd_create() {
  require_sbx
  load_profile
  local name="${SBX_NAME:-agent-platform-side-by-side}"
  local workspace="${SBX_WORKSPACE:-$repo_root}"
  local kit="$profile_kit"
  local cpus="$profile_cpus"
  local memory="$profile_memory"
  local readonly_env="${AP_SANDBOX_READONLY:-}"
  local -a egress_list=()
  local -a readonly_list=()
  local -a mixin_list=()
  local mixin
  for mixin in $profile_kits; do
    [[ -n "$mixin" ]] && mixin_list+=("$mixin")
  done

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --name) [[ $# -ge 2 ]] || die "--name requires a value"; name="$2"; shift 2 ;;
      --workspace) [[ $# -ge 2 ]] || die "--workspace requires a value"; workspace="$2"; shift 2 ;;
      --kit) [[ $# -ge 2 ]] || die "--kit requires a value"; kit="$2"; shift 2 ;;
      --mixin) [[ $# -ge 2 ]] || die "--mixin requires a value"; mixin_list+=("$2"); shift 2 ;;
      --cpus) [[ $# -ge 2 ]] || die "--cpus requires a value"; cpus="$2"; shift 2 ;;
      --memory) [[ $# -ge 2 ]] || die "--memory requires a value"; memory="$2"; shift 2 ;;
      --egress) [[ $# -ge 2 ]] || die "--egress requires a value"; egress_list+=("$2"); shift 2 ;;
      --read-only) [[ $# -ge 2 ]] || die "--read-only requires a value"; readonly_list+=("$2"); shift 2 ;;
      --help|-h) usage; exit 0 ;;
      *) die "unknown create option: $1" ;;
    esac
  done

  [[ "$profile_backend" == "docker-sandboxes" ]] || die "unsupported sandbox backend '$profile_backend' in project.yaml"
  [[ -n "$kit" ]] || die "sandbox kit is empty"
  [[ ! "$kit" =~ [[:space:]] ]] || die "invalid sandbox kit reference '$kit'"
  for mixin in "${mixin_list[@]}"; do
    [[ -n "$mixin" ]] || die "empty mixin kit reference"
    [[ ! "$mixin" =~ [[:space:]] ]] || die "invalid mixin kit reference '$mixin'"
    [[ "$mixin" != "$kit" ]] || die "base kit '$kit' duplicated as mixin"
  done
  [[ "$cpus" =~ ^[1-9][0-9]*$ ]] || die "invalid CPU limit '$cpus'"
  memory="$(normalize_memory "$memory")"
  [[ -n "$memory" ]] || die "sandbox memory limit is empty"
  [[ -d "$workspace" ]] || die "workspace '$workspace' does not exist"
  workspace="$(cd "$workspace" && pwd -P)"
  has_writable_label workspace || die "project.yaml sandbox writableAllowlist must include workspace"

  local state_dir local_state_dir agent_home tmp_dir local_agent_home local_tmp_dir
  state_dir="$(sandbox_state_dir "$name")"
  local_state_dir="$(sandbox_local_state_dir "$name")"
  agent_home="$state_dir/agent-home"
  tmp_dir="$state_dir/tmp"
  local_agent_home="$local_state_dir/agent-home"
  local_tmp_dir="$local_state_dir/tmp"
  mkdir -p "$local_state_dir"
  has_writable_label agent-home && mkdir -p "$local_agent_home"
  has_writable_label tmp && mkdir -p "$local_tmp_dir"

  local ro_value=""
  local -a ro_roots=()
  while IFS= read -r root; do
    [[ -n "$root" ]] || continue
    [[ "$root" == /* ]] || die "read-only root must be absolute: $root"
    ro_roots+=("$root")
    ro_value="${ro_value:+$ro_value:}$root"
  done < <(read_only_roots "$readonly_env")
  for extra in "${readonly_list[@]}"; do
    [[ "$extra" == /* ]] || die "read-only root must be absolute: $extra"
    ro_roots+=("$extra")
    ro_value="${ro_value:+$ro_value:}$extra"
  done

  local -a args=(--no-input create --name "$name" --cpus "$cpus" --memory "$memory" --no-progress)
  for mixin in "${mixin_list[@]}"; do
    [[ -n "$mixin" ]] && args+=(--kit "$mixin")
  done
  args+=("$kit" "$workspace")
  has_writable_label agent-home && args+=("$agent_home")
  has_writable_label tmp && args+=("$tmp_dir")
  local mounted ro
  for ro in "${ro_roots[@]}"; do
    mounted=false
    for existing in "$workspace" "$agent_home" "$tmp_dir"; do
      [[ "$existing" == "$ro" ]] && mounted=true
    done
    if [[ "$mounted" == false ]]; then
      args+=("$ro:ro")
    fi
  done

  local create_output
  if ! create_output="$(sbx "${args[@]}" 2>&1)"; then
    cleanup_state_dir "$name"
    if grep -Eiq 'kit|image|template|manifest unknown|pull access|denied|forbidden|403|not found' <<<"$create_output"; then
      die "sandbox kit '$kit' unavailable or invalid: $create_output"
    fi
    die "failed to create side-by-side sandbox '$name': $create_output"
  fi
  log "created side-by-side sandbox '$name' with kit '$kit' (cpus=$cpus memory=$memory workspace=$workspace)"

  if [[ ${#egress_list[@]} -gt 0 ]]; then
    local dest
    for dest in "${egress_list[@]}"; do
      dest="${dest//[$' \t\r\n']/}"
      [[ -n "$dest" ]] || die "empty egress destination"
      if ! sbx --no-input policy allow network --sandbox "$name" "$dest" >/dev/null 2>&1; then
        cleanup_sandbox "$name"
        die "failed to apply sandbox-scoped egress allow rule '$dest'"
      fi
    done
  fi

  local state_in_workspace=false
  case "$state_dir/" in
    "$workspace/"*) state_in_workspace=true ;;
  esac
  preflight_sandbox "$name" "$workspace" "$ro_value" "$state_in_workspace"
  printf '%s\n' "$name"
}

cmd_inspect() {
  require_sbx
  local name="${SBX_NAME:-agent-platform-side-by-side}"
  local -a extra=()
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --name) [[ $# -ge 2 ]] || die "--name requires a value"; name="$2"; shift 2 ;;
      --help|-h) usage; exit 0 ;;
      *) extra+=("$1"); shift ;;
    esac
  done
  sbx --no-input inspect "$name" "${extra[@]}"
}

cmd_exec() {
  require_sbx
  local name="${SBX_NAME:-agent-platform-side-by-side}"
  local workdir=""
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --name) [[ $# -ge 2 ]] || die "--name requires a value"; name="$2"; shift 2 ;;
      --workdir|-w) [[ $# -ge 2 ]] || die "--workdir requires a value"; workdir="$2"; shift 2 ;;
      --help|-h) usage; exit 0 ;;
      --) shift; break ;;
      *) break ;;
    esac
  done
  [[ $# -gt 0 ]] || die "exec requires a command after '--' or as arguments"
  local -a exec_args=(--no-input exec)
  if [[ -n "$workdir" ]]; then
    exec_args+=(-w "$workdir")
  fi
  if [[ -t 0 && -t 1 ]]; then
    exec_args+=(-i -t)
  fi
  exec_args+=("$name" -- "$@")
  exec sbx "${exec_args[@]}"
}

cmd_stop() {
  require_sbx
  local name="${SBX_NAME:-agent-platform-side-by-side}"
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --name) [[ $# -ge 2 ]] || die "--name requires a value"; name="$2"; shift 2 ;;
      --help|-h) usage; exit 0 ;;
      *) die "unknown stop option: $1" ;;
    esac
  done
  timeout "$sbx_stop_grace" sbx --no-input stop "$name"
}

cmd_remove() {
  require_sbx
  local name="${SBX_NAME:-agent-platform-side-by-side}"
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --name) [[ $# -ge 2 ]] || die "--name requires a value"; name="$2"; shift 2 ;;
      --force|-f) shift ;;
      --help|-h) usage; exit 0 ;;
      *) die "unknown remove option: $1" ;;
    esac
  done
  timeout "$sbx_cleanup_grace" sbx --no-input stop "$name" >/dev/null 2>&1 || true
  local remove_output
  if ! remove_output="$(timeout 10 sbx --no-input rm "$name" --force 2>&1)"; then
    if ! grep -Eiq 'not found|no such' <<<"$remove_output"; then
      die "failed to remove sandbox '$name': $remove_output"
    fi
  fi
  cleanup_state_dir "$name"
  if sbx --no-input ls -q 2>/dev/null | grep -Fxq "$name"; then
    die "sandbox '$name' still present after removal"
  fi
  log "removed side-by-side sandbox '$name'"
}

if [[ $# -gt 0 ]]; then
  case "$1" in
    create) shift; cmd_create "$@"; exit 0 ;;
    inspect) shift; cmd_inspect "$@"; exit 0 ;;
    exec) shift; cmd_exec "$@"; exit 0 ;;
    stop) shift; cmd_stop "$@"; exit 0 ;;
    remove|rm) shift; cmd_remove "$@"; exit 0 ;;
    deployment-test) shift; exec "$repo_root/sbx/deployment-test.sh" "$@" ;;
    --help|-h)
      usage
      exit 0
      ;;
  esac
fi

while [[ $# -gt 0 ]]; do
  case "$1" in
    --update-key|--set-key|-u)
      update_key=true
      ;;
    --help|-h)
      usage
      exit 0
      ;;
    *)
      die "unknown option: $1"
      ;;
  esac
  shift
done

if ! command -v sbx >/dev/null 2>&1; then
  echo "sbx is required: install Docker Sandboxes first." >&2
  exit 1
fi

existing_secrets="$(
  sbx secret ls --json 2>/dev/null |
    node -e '
const fs = require("fs");
const sandbox = process.argv[1];
const data = JSON.parse(fs.readFileSync(0, "utf8"));
for (const secret of data.custom_secrets || []) {
  const targets = secret.targets || [];
  const relevantScope = secret.scope === "global" || secret.scope === sandbox;
  if (secret.env === "DEEPSEEK_API_KEY" && relevantScope && targets.includes("api.deepseek.com")) {
    console.log(`${secret.scope}\t${secret.placeholder}`);
  }
}
' "$sandbox_name"
)"

set_key() {
  local key="$1"
  local updated=false
  if [[ -n "$existing_secrets" ]]; then
    while IFS=$'\t' read -r scope placeholder; do
      [[ -n "$placeholder" ]] || continue
      if [[ "$scope" == "global" ]]; then
        printf '%s' "$key" |
          sbx secret set-custom \
            --host api.deepseek.com \
            --env DEEPSEEK_API_KEY \
            --placeholder "$placeholder" \
            --value-stdin
      else
        printf '%s' "$key" |
          sbx secret set-custom \
            --sandbox "$scope" \
            --host api.deepseek.com \
            --env DEEPSEEK_API_KEY \
            --placeholder "$placeholder" \
            --value-stdin
      fi
      updated=true
    done <<<"$existing_secrets"
  fi
  if [[ "$updated" == false ]]; then
    printf '%s' "$key" |
      sbx secret set-custom \
        --host api.deepseek.com \
        --env DEEPSEEK_API_KEY \
        --value-stdin
  fi
}

if [[ "$update_key" == true ]]; then
  if [[ -n "${DEEPSEEK_API_KEY:-}" ]]; then
    new_key="$DEEPSEEK_API_KEY"
  else
    read -r -s -p "Enter the new DeepSeek API key: " new_key
    printf '\n' >&2
  fi
  if [[ -z "$new_key" ]]; then
    echo "DeepSeek API key is empty." >&2
    exit 1
  fi
  set_key "$new_key"
elif [[ -n "${DEEPSEEK_API_KEY:-}" ]]; then
  set_key "$DEEPSEEK_API_KEY"
else
  if [[ -n "$existing_secrets" ]]; then
    echo "Using existing DeepSeek sbx secret for DEEPSEEK_API_KEY." >&2
  else
    echo "DEEPSEEK_API_KEY is not set." >&2
    read -r -p "Press Enter to enter the DeepSeek API key in the sbx prompt..." _
    sbx secret set-custom \
      --host api.deepseek.com \
      --env DEEPSEEK_API_KEY
  fi
fi

sbx kit validate "$kit_dir" --kit-arg "deepseek_model=$deepseek_model"

if [[ "$nix_direnv_local_cache" == "$default_local_cache" ]]; then
  if ! curl -fsS --max-time 2 http://127.0.0.1:8080/nix-cache-info >/dev/null 2>&1; then
    echo "Local Nix cache is not reachable on the host at 127.0.0.1:8080; disabling localCache." >&2
    echo "Set NIX_DIRENV_KIT_LOCAL_CACHE to use another address (empty disables it)." >&2
    nix_direnv_local_cache=""
  fi
fi

if inspect_json="$(sbx inspect "$sandbox_name" --json 2>/dev/null)"; then
  has_nix_direnv="$(
    node -e '
const info = JSON.parse(process.argv[1]);
const kits = info.kits || [];
console.log(kits.some((k) => k.includes("nix-direnv-kit")) ? "1" : "0");
' "$inspect_json"
  )"
  has_sbx_cli="$(
    node -e '
const info = JSON.parse(process.argv[1]);
const mounts = info.host_mounts || [];
console.log(mounts.some((m) => m.container_target === "/usr/local/libexec/sbx") ? "1" : "0");
' "$inspect_json"
  )"
  if [[ "$has_nix_direnv" != "1" || "$has_sbx_cli" != "1" ]]; then
    echo "Existing sandbox '$sandbox_name' is missing the nix-direnv kit or the sbx CLI/daemon mounts." >&2
    echo "In-sandbox sbx requires recreating it: sbx rm '$sandbox_name' -f && ./sbx/setup-sbx.sh" >&2
    exit 1
  fi
  echo "Reusing existing sandbox '$sandbox_name' (its original kit configuration is kept)."
  exec sbx run --name "$sandbox_name"
fi

run_args=(
  --name "$sandbox_name"
  --kit "$kit_dir"
  --kit-arg "deepseek_model=$deepseek_model"
  --kit "$nix_direnv_kit"
)
if [[ -n "$nix_direnv_local_cache" ]]; then
  run_args+=(--kit-arg "nix-direnv-kit.localCache=$nix_direnv_local_cache")
fi

workspace_args=("$repo_root")
while IFS= read -r mount; do
  [[ -n "$mount" ]] && workspace_args+=("$mount")
done < <(sbx_cli_mounts)

exec sbx run opencode "${run_args[@]}" "${workspace_args[@]}"
