#!/usr/bin/env bash
# Provision Forgejo users, a dedicated test repository, branch protection,
# webhook, runner registration token and secret files for real-repo dogfooding.
#
# Works against a Forgejo 17 host (NixOS example host or composed/standalone
# Forgejo) where the `forgejo` CLI and its work-path/config are available for
# user/token/runner-token administration. Secrets are written only to files in
# OUTPUT_DIR (mode 0600) and never printed.
#
# Required env:
#   FORGEJO_ADMIN_PASSWORD  password for FORGEJO_ADMIN_USER (default fixture)
# Optional env:
#   FORGEJO_URL (http://127.0.0.1:3000)
#   FORGEJO_ADMIN_USER (fixture)
#   FORGEJO_BIN (forgejo)
#   FORGEJO_WORK_PATH (/var/lib/forgejo)
#   FORGEJO_CONFIG ($FORGEJO_WORK_PATH/custom/conf/app.ini)
#   REPO_OWNER (FORGEJO_ADMIN_USER), REPO_NAME (dogfood-test)
#   REPO_SOURCE_DIR (tests/fixtures/dogfood-repo)
#   SERVICE_USER (agent-service), REVIEWER_USER (human-reviewer), BOT_USER (project-bot)
#   SERVICE_TOKEN_NAME (provision-service), BOT_TOKEN_NAME (provision-bot)
#   CI_CONTEXT (ci/test), RUNNER_LABEL (agent-platform), RUNNER_NAME (agent-platform-runner)
#   WEBHOOK_URL (optional; when empty webhook creation is skipped)
#   WEBHOOK_SECRET (optional; generated when WEBHOOK_URL is set)
#   OUTPUT_DIR (./forgejo-provision)
#   FORGEJO_USER_PASSWORD (optional; otherwise generated and stored in provision.json)
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

forgejo_bin="${FORGEJO_BIN:-forgejo}"
forgejo_url="${FORGEJO_URL:-http://127.0.0.1:3000}"
forgejo_url="${forgejo_url%/}"
admin_user="${FORGEJO_ADMIN_USER:-fixture}"
admin_password="${FORGEJO_ADMIN_PASSWORD:-}"
work_path="${FORGEJO_WORK_PATH:-/var/lib/forgejo}"
config="${FORGEJO_CONFIG:-$work_path/custom/conf/app.ini}"
repo_owner="${REPO_OWNER:-$admin_user}"
repo_name="${REPO_NAME:-dogfood-test}"
source_dir="${REPO_SOURCE_DIR:-$repo_root/tests/fixtures/dogfood-repo}"
service_user="${SERVICE_USER:-agent-service}"
reviewer_user="${REVIEWER_USER:-human-reviewer}"
bot_user="${BOT_USER:-project-bot}"
ci_context="${CI_CONTEXT:-ci/test}"
runner_label="${RUNNER_LABEL:-agent-platform}"
runner_name="${RUNNER_NAME:-agent-platform-runner}"
output_dir="${OUTPUT_DIR:-$repo_root/forgejo-provision}"
webhook_url="${WEBHOOK_URL:-}"
webhook_secret="${WEBHOOK_SECRET:-}"

fail() { echo "error: $*" >&2; exit 1; }
for tool in curl git node "$forgejo_bin"; do
  command -v "$tool" >/dev/null 2>&1 || fail "required tool '$tool' unavailable"
done
[[ -n "$admin_password" ]] || fail "FORGEJO_ADMIN_PASSWORD is required"
[[ -f "$source_dir/project.yaml" ]] || fail "repository source not found: $source_dir"
[[ -f "$config" ]] || fail "Forgejo config not found: $config (set FORGEJO_CONFIG/FORGEJO_WORK_PATH)"

forgejo_cli() {
  "$forgejo_bin" "$@" --work-path "$work_path" --config "$config"
}
json_field() {
  node -e 'let d="";process.stdin.on("data",c=>d+=c).on("end",()=>{if(!d.trim())process.exit(0);const j=JSON.parse(d);let v=j;for(const k of process.argv.slice(1))v=v?.[k];if(v!==undefined)console.log(v)})' "$@"
}
generate_secret() { head -c 24 /dev/urandom | base64 -w0 | tr '+/' '_-'; }
generate_password() { od -An -N18 -tx1 /dev/urandom | tr -d ' \n'; }

for _ in $(seq 1 120); do
  if curl -fsS "$forgejo_url/api/v1/version" >/dev/null 2>&1; then break; fi
  sleep 0.5
done
curl -fsS "$forgejo_url/api/v1/version" >/dev/null || fail "Forgejo is not reachable at $forgejo_url"

# Ensure the admin user exists via CLI (idempotent; an existing user is kept).
forgejo_cli admin user create --username "$admin_user" --password "$admin_password" --email "$admin_user@example.invalid" --admin --must-change-password=false >/dev/null 2>&1 || true
admin_auth="$(printf '%s:%s' "$admin_user" "$admin_password" | base64 -w0)"
if [[ "$(curl -sS -o /dev/null -w '%{http_code}' -u "$admin_user:$admin_password" "$forgejo_url/api/v1/user")" != "200" ]]; then
  fail "Forgejo admin authentication failed for user '$admin_user'"
fi

if [[ -z "${FORGEJO_USER_PASSWORD:-}" ]]; then
  user_password="$(generate_password)"
else
  user_password="$FORGEJO_USER_PASSWORD"
fi

for username in "$service_user" "$reviewer_user" "$bot_user"; do
  forgejo_cli admin user create --username "$username" --password "$user_password" --email "$username@example.invalid" --must-change-password=false >/dev/null 2>&1 || true
done

suffix="$(date +%s)-$$"
service_token="$(forgejo_cli admin user generate-access-token --username "$service_user" --token-name "provision-service-$suffix" --scopes write:repository --raw | tr -d '\r\n')"
bot_token="$(forgejo_cli admin user generate-access-token --username "$bot_user" --token-name "provision-bot-$suffix" --scopes "write:repository,write:issue" --raw | tr -d '\r\n')"
[[ -n "$service_token" && -n "$bot_token" ]] || fail "failed to generate Forgejo user tokens"

api_status="$(curl -sS -o /dev/null -w '%{http_code}' -u "$admin_user:$admin_password" -H 'Content-Type: application/json' \
  -d "{\"name\":\"$repo_name\",\"auto_init\":false,\"default_branch\":\"main\"}" "$forgejo_url/api/v1/user/repos")"
if [[ "$repo_owner" != "$admin_user" ]]; then
  org_status="$(curl -sS -o /dev/null -w '%{http_code}' -u "$admin_user:$admin_password" -H 'Content-Type: application/json' \
    -d "{\"username\":\"$repo_owner\"}" "$forgejo_url/api/v1/admin/users/$admin_user/orgs")"
  [[ "$org_status" == "201" || "$org_status" == "409" || "$org_status" == "422" ]] || fail "failed to create organization '$repo_owner' ($org_status)"
  api_status="$(curl -sS -o /dev/null -w '%{http_code}' -u "$admin_user:$admin_password" -H 'Content-Type: application/json' \
    -d "{\"name\":\"$repo_name\",\"auto_init\":false,\"default_branch\":\"main\"}" "$forgejo_url/api/v1/orgs/$repo_owner/repos")"
fi
case "$api_status" in
  201|409|422) ;;
  *) fail "failed to create repository $repo_owner/$repo_name (HTTP $api_status)" ;;
esac
for collaborator in "$service_user:admin" "$reviewer_user:write" "$bot_user:write"; do
  username="${collaborator%%:*}"
  permission="${collaborator##*:}"
  status="$(curl -sS -o /dev/null -w '%{http_code}' -X PUT -u "$admin_user:$admin_password" -H 'Content-Type: application/json' \
    -d "{\"permission\":\"$permission\"}" "$forgejo_url/api/v1/repos/$repo_owner/$repo_name/collaborators/$username")"
  case "$status" in
    200|201|204) ;;
    *) fail "failed to set collaborator $username permission ($status)" ;;
  esac
done

repo_url="$forgejo_url/$repo_owner/$repo_name.git"
work_dir="$(mktemp -d /tmp/agent-platform-forgejo-provision.XXXXXX)"
cleanup() { rm -rf "$work_dir"; }
trap cleanup EXIT
if [[ "$(git ls-remote "$repo_url" refs/heads/main 2>/dev/null | wc -l)" == "0" ]]; then
  git init -q -b main "$work_dir/checkout"
  (cd "$source_dir" && tar cf - .) | (cd "$work_dir/checkout" && tar xf -)
  git -C "$work_dir/checkout" add -A
  GIT_AUTHOR_DATE='2026-12-26T12:00:00Z' GIT_COMMITTER_DATE='2026-12-26T12:00:00Z' \
    git -C "$work_dir/checkout" -c user.name='Dogfood Fixture' -c user.email='dogfood@example.invalid' commit -qm "Seed dedicated dogfood test repository"
  revision="$(git -C "$work_dir/checkout" rev-parse HEAD)"
  GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=http.extraHeader GIT_CONFIG_VALUE_0="Authorization: Basic $admin_auth" \
    git -C "$work_dir/checkout" push -q "$repo_url" HEAD:main
  # Forgejo marks the repository non-empty asynchronously via its push queue.
  for _ in $(seq 1 100); do
    repo_empty="$(curl -fsS -u "$admin_user:$admin_password" "$forgejo_url/api/v1/repos/$repo_owner/$repo_name" | json_field empty || true)"
    [[ "$repo_empty" == "false" ]] && break
    sleep 0.1
  done
  [[ "${repo_empty:-}" == "false" ]] || fail "repository $repo_owner/$repo_name stayed empty after initial push"
else
  revision="$(git ls-remote "$repo_url" refs/heads/main | awk '{print $1}')"
  echo "Repository $repo_owner/$repo_name already has main at $revision; keeping existing history"
fi

protection_get="$(curl -sS -o /dev/null -w '%{http_code}' -u "$admin_user:$admin_password" "$forgejo_url/api/v1/repos/$repo_owner/$repo_name/branch_protections/main")"
if [[ "$protection_get" == "404" ]]; then
  protection_status="$(curl -sS -o /dev/null -w '%{http_code}' -u "$admin_user:$admin_password" -H 'Content-Type: application/json' \
    -d "{\"branch_name\":\"main\",\"rule_name\":\"main\",\"required_approvals\":1,\"apply_to_admins\":true,\"enable_push\":false,\"enable_status_check\":true,\"status_check_contexts\":[\"$ci_context\"]}" \
    "$forgejo_url/api/v1/repos/$repo_owner/$repo_name/branch_protections")"
  [[ "$protection_status" == "201" || "$protection_status" == "200" ]] || fail "failed to create branch protection ($protection_status)"
elif [[ "$protection_get" != "200" ]]; then
  fail "failed to inspect branch protection ($protection_get)"
fi

webhook_secret_file=""
if [[ -n "$webhook_url" ]]; then
  [[ -n "$webhook_secret" ]] || webhook_secret="$(generate_secret)"
  existing_hooks="$(curl -fsS -u "$admin_user:$admin_password" "$forgejo_url/api/v1/repos/$repo_owner/$repo_name/hooks")"
  webhook_exists="$(node -e 'const hooks=JSON.parse(process.argv[1]); const url=process.argv[2]; console.log(hooks.some(h=>h.config?.url===url)?"yes":"no")' "$existing_hooks" "$webhook_url")"
  if [[ "$webhook_exists" != "yes" ]]; then
    hook_status="$(curl -sS -o /dev/null -w '%{http_code}' -u "$admin_user:$admin_password" -H 'Content-Type: application/json' \
      -d "{\"type\":\"forgejo\",\"config\":{\"url\":\"$webhook_url\",\"content_type\":\"json\",\"secret\":\"$webhook_secret\"},\"events\":[\"push\",\"pull_request\"],\"active\":true}" \
      "$forgejo_url/api/v1/repos/$repo_owner/$repo_name/hooks")"
    [[ "$hook_status" == "201" || "$hook_status" == "200" ]] || fail "failed to create webhook ($hook_status)"
  fi
fi

runner_token="$(forgejo_cli forgejo-cli actions generate-runner-token --scope "$repo_owner/$repo_name" | tr -d '\r\n')"
[[ -n "$runner_token" ]] || fail "failed to generate runner registration token"

umask 077
mkdir -p "$output_dir"
chmod 0700 "$output_dir"
printf 'Basic %s\n' "$(printf '%s:%s' "$service_user" "$service_token" | base64 -w0)" > "$output_dir/forgejo-authorization"
printf '%s\n' "$bot_token" > "$output_dir/forgejo-bot-token"
printf 'TOKEN=%s\n' "$runner_token" > "$output_dir/forgejo-runner-token.env"
if [[ -n "$webhook_url" ]]; then
  printf '%s\n' "$webhook_secret" > "$output_dir/forgejo-webhook-secret"
fi
chmod 0600 "$output_dir"/*
node - "$output_dir/provision.json" "$forgejo_url" "$repo_url" "$revision" "$repo_owner" "$repo_name" "$admin_user" "$service_user" "$reviewer_user" "$user_password" "$bot_user" "$ci_context" "$runner_label" "$webhook_url" <<'NODE'
const fs = require('fs');
const [out, forgejoUrl, repositoryUrl, revision, repositoryOwner, repositoryName, adminUser, serviceUser, reviewerUser, reviewerPassword, botUser, ciContext, runnerLabel, webhookUrl] = process.argv.slice(2);
fs.writeFileSync(out, JSON.stringify({
  forgejoUrl, repositoryUrl, revision, repositoryOwner, repositoryName,
  adminUser, serviceUser, reviewerUser, reviewerPassword, botUser,
  ciContext, runnerLabel, webhookUrl
}, null, 2) + '\n');
NODE
chmod 0600 "$output_dir/provision.json"

echo "Provisioned Forgejo repository $repo_owner/$repo_name at $revision"
echo "Secret/output files written under $output_dir (0600):"
for file in forgejo-authorization forgejo-bot-token forgejo-runner-token.env provision.json; do
  [[ -f "$output_dir/$file" ]] && echo "  $file"
done
if [[ -n "$webhook_url" ]]; then echo "  forgejo-webhook-secret"; fi
echo "Next: configure AP_FORGEJO_URL=$forgejo_url, AP_FORGEJO_AUTHORIZATION_FILE=$output_dir/forgejo-authorization,"
echo "AP_FORGEJO_CI_CONTEXT=$ci_context, AP_FORGEJO_CI_ACTOR=<ci actor>,"
echo "worker runner token from $output_dir/forgejo-runner-token.env (runner label $runner_label),"
echo "and reviewer credentials from $output_dir/provision.json."
