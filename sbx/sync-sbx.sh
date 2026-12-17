#!/usr/bin/env bash
# Local development helper: sync the repository between the host and the sbx
# sandbox workspace. The default setup bind-mounts the repository, so both
# directions are already shared live; push/pull handle non-mounted workspaces.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
sandbox_name="${SBX_NAME:-agent-platform-deepseek}"
direction="${1:-}"

if [[ -n "$direction" && "$direction" != "push" && "$direction" != "pull" ]]; then
  echo "usage: $0 [push|pull]" >&2
  echo "  push  copy local repository into the sandbox workspace" >&2
  echo "  pull  copy sandbox workspace into the local repository" >&2
  exit 2
fi

if ! command -v sbx >/dev/null 2>&1; then
  echo "sbx is required: install Docker Sandboxes first." >&2
  exit 1
fi

inspect_json="$(sbx inspect "$sandbox_name" --json 2>/dev/null)" || {
  echo "Sandbox '$sandbox_name' not found; run ./sbx/setup-sbx.sh first or set SBX_NAME." >&2
  exit 1
}

read -r workspace bind_mounted <<EOF
$(node -e '
const info = JSON.parse(process.argv[1]);
const repo = process.argv[2];
const workspace = info.workspace || info.effective_working_dir || "";
const mounts = info.host_mounts || [];
const mounted = mounts.some((m) =>
  m.container_target === workspace &&
  m.host_path === repo &&
  m.read_only === false
);
console.log(`${workspace}\t${mounted ? "1" : "0"}`);
' "$inspect_json" "$repo_root")
EOF

if [[ "$bind_mounted" == "1" ]]; then
  echo "Workspace '$workspace' is bind-mounted read-write from '$repo_root'."
  echo "Local and sandbox files are already shared in both directions; nothing to copy."
  exit 0
fi

if [[ -z "$direction" ]]; then
  echo "usage: $0 [push|pull]" >&2
  echo "  push  copy local repository into the sandbox workspace" >&2
  echo "  pull  copy sandbox workspace into the local repository" >&2
  exit 2
fi

if [[ -z "$workspace" ]]; then
  echo "Sandbox '$sandbox_name' has no workspace to sync." >&2
  exit 1
fi

case "$direction" in
  push)
    echo "Syncing local repository '$repo_root' -> '$sandbox_name:$workspace'..."
    tar -C "$repo_root" -cf - . |
      sbx exec -i "$sandbox_name" -- tar -C "$workspace" -xf -
    ;;
  pull)
    echo "Syncing sandbox workspace '$sandbox_name:$workspace' -> '$repo_root'..."
    sbx exec "$sandbox_name" -- tar -C "$workspace" -cf - . |
      tar -C "$repo_root" -xf -
    ;;
esac
