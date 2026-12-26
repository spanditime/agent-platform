#!/usr/bin/env bash
# Fixture: run scripts/provision-forgejo-repo.sh against a disposable Forgejo
# 17.0.2 instance and verify repository, branch protection, webhook, runner
# token file, secret redaction and idempotent rerun.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$repo_root"

fixture_dir="$(mktemp -d /tmp/agent-platform-forgejo-provision.XXXXXX)"
port="$(node -e 'const net=require("net");const s=net.createServer();s.listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')"
cleanup() {
  kill "${server_pid:-}" 2>/dev/null || true
  wait "${server_pid:-}" 2>/dev/null || true
  rm -rf "$fixture_dir"
}
trap cleanup EXIT

mkdir -p "$fixture_dir/log" "$fixture_dir/repos"
cat >"$fixture_dir/app.ini" <<INI
APP_NAME = Provision Fixture
RUN_MODE = prod
[server]
HTTP_ADDR = 127.0.0.1
HTTP_PORT = $port
ROOT_URL = http://127.0.0.1:$port/
DISABLE_SSH = true
[database]
DB_TYPE = sqlite3
PATH = $fixture_dir/forgejo.db
[repository]
ROOT = $fixture_dir/repos
[security]
INSTALL_LOCK = true
SECRET_KEY = provision-fixture-secret
[service]
DISABLE_REGISTRATION = true
[actions]
ENABLED = true
[log]
MODE = file
LEVEL = error
ROOT_PATH = $fixture_dir/log
INI
forgejo web --work-path "$fixture_dir" --config "$fixture_dir/app.ini" --pid "$fixture_dir/pid" --quiet >"$fixture_dir/server.out" 2>"$fixture_dir/server.err" &
server_pid=$!
for _ in $(seq 1 100); do
  if curl -fsS "http://127.0.0.1:$port/api/v1/version" >/dev/null 2>&1; then break; fi
  sleep 0.1
done

base="http://127.0.0.1:$port"
FORGEJO_URL="$base" FORGEJO_ADMIN_PASSWORD=provision-fixture-password FORGEJO_WORK_PATH="$fixture_dir" FORGEJO_CONFIG="$fixture_dir/app.ini" \
  OUTPUT_DIR="$fixture_dir/out1" WEBHOOK_URL="http://127.0.0.1:9999/v1/events/forgejo" CI_CONTEXT=ci/test \
  bash scripts/provision-forgejo-repo.sh >"$fixture_dir/provision1.out" 2>"$fixture_dir/provision1.err"

for file in forgejo-authorization forgejo-bot-token forgejo-runner-token.env forgejo-webhook-secret provision.json; do
  [[ -f "$fixture_dir/out1/$file" ]] || { echo "missing provisioning output $file" >&2; exit 1; }
  [[ "$(stat -c '%a' "$fixture_dir/out1/$file")" == "600" ]] || { echo "$file is not mode 0600" >&2; exit 1; }
done
grep -q '^Basic ' "$fixture_dir/out1/forgejo-authorization"
grep -q '^TOKEN=' "$fixture_dir/out1/forgejo-runner-token.env"

protection="$(curl -fsS -u "fixture:provision-fixture-password" "$base/api/v1/repos/fixture/dogfood-test/branch_protections/main")"
node -e 'const p=JSON.parse(process.argv[1]); if(p.branch_name!=="main"||p.required_approvals!==1||p.apply_to_admins!==true||!p.status_check_contexts.includes("ci/test"))process.exit(1)' "$protection"
hooks="$(curl -fsS -u "fixture:provision-fixture-password" "$base/api/v1/repos/fixture/dogfood-test/hooks")"
node -e 'const h=JSON.parse(process.argv[1]); if(!h.some(x=>x.config&&x.config.url==="http://127.0.0.1:9999/v1/events/forgejo"))process.exit(1)' "$hooks"
if ! curl -fsS -u "fixture:provision-fixture-password" "$base/api/v1/repos/fixture/dogfood-test/raw/project.yaml?ref=main" | grep -q 'dogfood-test'; then
  echo "seeded project.yaml not found in Forgejo repository" >&2
  exit 1
fi

bot_token="$(cat "$fixture_dir/out1/forgejo-bot-token")"
webhook_secret="$(cat "$fixture_dir/out1/forgejo-webhook-secret")"
reviewer_password="$(node -e 'console.log(require(process.argv[1]).reviewerPassword)' "$fixture_dir/out1/provision.json")"
for secret in "$bot_token" "$webhook_secret" "$reviewer_password"; do
  if rg -Fq "$secret" "$fixture_dir/provision1.out" "$fixture_dir/provision1.err"; then
    echo "provisioning output leaked a secret" >&2
    exit 1
  fi
done

# Rerun against the existing repository and hooks/tokens: must stay idempotent.
FORGEJO_URL="$base" FORGEJO_ADMIN_PASSWORD=provision-fixture-password FORGEJO_WORK_PATH="$fixture_dir" FORGEJO_CONFIG="$fixture_dir/app.ini" \
  OUTPUT_DIR="$fixture_dir/out2" WEBHOOK_URL="http://127.0.0.1:9999/v1/events/forgejo" CI_CONTEXT=ci/test \
  bash scripts/provision-forgejo-repo.sh >"$fixture_dir/provision2.out" 2>"$fixture_dir/provision2.err"
grep -q 'already has main' "$fixture_dir/provision2.out"
hooks_after="$(curl -fsS -u "fixture:provision-fixture-password" "$base/api/v1/repos/fixture/dogfood-test/hooks")"
node -e 'const h=JSON.parse(process.argv[1]); if(h.length!==1)process.exit(1)' "$hooks_after"

echo "Forgejo provisioning fixture passed: repo, branch protection, webhook, runner token, redaction and idempotent rerun verified"
