#!/usr/bin/env bash
# Local development helper: store a DeepSeek custom sbx secret and launch the
# OpenCode sandbox with the in-repo DeepSeek mixin.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
kit_dir="$repo_root/sbx/opencode-deepseek"
sandbox_name="${SBX_NAME:-agent-platform-deepseek}"
deepseek_model="${DEEPSEEK_MODEL:-deepseek-flash}"
nix_direnv_kit="${NIX_DIRENV_KIT_REF:-docker.io/matthisk/nix-direnv-kit:0.2.0}"
default_local_cache="http://host.docker.internal:8080"
nix_direnv_local_cache="${NIX_DIRENV_KIT_LOCAL_CACHE-$default_local_cache}"
update_key=false

while [[ $# -gt 0 ]]; do
  case "$1" in
    --update-key|--set-key|-u)
      update_key=true
      ;;
    --help|-h)
      echo "usage: $0 [--update-key]"
      echo "  --update-key  replace the stored DeepSeek custom secret"
      exit 0
      ;;
    *)
      echo "unknown option: $1" >&2
      echo "usage: $0 [--update-key]" >&2
      exit 2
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
  if [[ "$has_nix_direnv" != "1" ]]; then
    echo "Existing sandbox '$sandbox_name' does not include the nix-direnv kit." >&2
    echo "Add it with: sbx kit add '$sandbox_name' '$nix_direnv_kit'" >&2
    echo "or recreate: sbx rm '$sandbox_name' -f && ./sbx/setup-sbx.sh" >&2
  else
    echo "Reusing existing sandbox '$sandbox_name' (its original kit configuration is kept)."
  fi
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

exec sbx run opencode "${run_args[@]}" "$repo_root"
