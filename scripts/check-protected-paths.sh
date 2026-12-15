#!/usr/bin/env bash
# Repository-owned protected-path guard. Run in CI or from a pre-commit hook
# against a base revision. It independently rejects changes to human-owned paths.
set -euo pipefail
base="${1:-HEAD}"
if ! git rev-parse --verify "${base}^{commit}" >/dev/null 2>&1; then
  echo "protected-path check: unknown base revision $base" >&2
  exit 2
fi
is_authorized() {
  local path="$1" entry
  IFS=',' read -r -a entries <<< "${AP_PROTECTED_PATH_AUTHORIZATIONS:-}"
  for entry in "${entries[@]}"; do
    [[ -n "$entry" && "$entry" == "$path" ]] && return 0
  done
  return 1
}
is_protected() {
  case "$1" in
    .agent-platform/agents.yml|.agents/roles/*|openspec/specs/*|docs/product/roadmap.yaml|docs/governance/policy.yaml|project.yaml) return 0 ;;
    *) return 1 ;;
  esac
}
failed=0
while IFS= read -r -d '' path; do
  [[ -z "$path" ]] && continue
  if is_protected "$path" && ! is_authorized "$path"; then
    echo "protected-path check: refusing change to human-owned path $path" >&2
    failed=1
  fi
done < <(git diff --name-only --diff-filter=ACMRTUXB -z "$base" --)
if [[ "$failed" -ne 0 ]]; then
  echo "protected-path check failed; obtain explicit human approval naming each path and revision" >&2
  exit 1
fi
echo "protected-path check passed against $base"
