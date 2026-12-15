#!/usr/bin/env bash
set -euo pipefail
repo="$(mktemp -d /tmp/agent-platform-protected-paths.XXXXXX)"
trap 'rm -rf "$repo"' EXIT
git -C "$repo" init -q
git -C "$repo" config user.name Fixture
git -C "$repo" config user.email fixture@example.invalid
mkdir -p "$repo/openspec/specs" "$repo/.agents/roles" "$repo/.agent-platform" "$repo/docs/product" "$repo/docs/governance" "$repo/cmd"
printf 'accepted\n' > "$repo/openspec/specs/spec.md"
printf 'role\n' > "$repo/.agents/roles/developer.yaml"
printf 'version: 1\n' > "$repo/.agent-platform/agents.yml"
printf 'roadmap\n' > "$repo/docs/product/roadmap.yaml"
printf 'policy\n' > "$repo/docs/governance/policy.yaml"
printf 'manifest\n' > "$repo/project.yaml"
printf 'code\n' > "$repo/cmd/main.go"
git -C "$repo" add .
git -C "$repo" commit -qm baseline
base="$(git -C "$repo" rev-parse HEAD)"
script="$(cd "$(dirname "$0")" && pwd)/check-protected-paths.sh"

cd "$repo"
printf 'changed\n' >> openspec/specs/spec.md
if "$script" "$base" >/dev/null 2>&1; then
  echo "protected-path hook accepted an accepted-spec edit" >&2
  exit 1
fi
git checkout -q -- openspec/specs/spec.md
printf 'changed\n' >> project.yaml
if "$script" "$base" >/dev/null 2>&1; then
  echo "protected-path hook accepted a manifest edit" >&2
  exit 1
fi
AP_PROTECTED_PATH_AUTHORIZATIONS="project.yaml" "$script" "$base" >/dev/null
git checkout -q -- project.yaml
printf 'changed\n' >> cmd/main.go
"$script" "$base" >/dev/null
echo "Independent protected-path hook rejected protected edits and accepted code-only and explicitly authorized edits"
