#!/bin/sh
set -eu

STATE_DIR="${STATE_DIR:-/state}"
FIXTURE_REPO="${FIXTURE_REPO:-/fixture-repository}"
FORGEJO_URL="${FORGEJO_URL:-http://forgejo:3000}"
CONFIG="${GITEA_APP_INI:-/var/lib/gitea/custom/conf/app.ini}"
WORK_DIR="${GITEA_WORK_DIR:-/var/lib/gitea}"

admin_user=fixture
service_user=agent-service
reviewer_user=human-reviewer
bot_user=project-bot
password="compose-test-password-123"

wait_for_forgejo() {
  i=0
  while ! curl -fsS "$FORGEJO_URL/api/v1/version" >/dev/null 2>&1; do
    i=$((i + 1))
    if [ "$i" -ge 120 ]; then
      echo "Forgejo did not become ready" >&2
      exit 1
    fi
    sleep 1
  done
  i=0
  while [ ! -f "$CONFIG" ]; do
    i=$((i + 1))
    if [ "$i" -ge 120 ]; then
      echo "Forgejo configuration was not created at $CONFIG" >&2
      exit 1
    fi
    sleep 1
  done
}

forgejo_cli() {
  /usr/local/bin/forgejo "$@" --work-path "$WORK_DIR" --config "$CONFIG"
}

create_user() {
  username="$1"
  if [ "$username" = "$admin_user" ]; then
    forgejo_cli admin user create --username "$username" --password "$password" --email "$username@example.invalid" --admin --must-change-password=false >/dev/null 2>&1 || true
  else
    forgejo_cli admin user create --username "$username" --password "$password" --email "$username@example.invalid" --must-change-password=false >/dev/null 2>&1 || true
  fi
}

generate_token() {
  username="$1"
  suffix="$$-$(date +%s)-$(head -c 4 /dev/urandom | od -An -tx1 | tr -d ' \n')"
  token_name="$2-$suffix"
  scopes="$3"
  forgejo_cli admin user generate-access-token --username "$username" --token-name "$token_name" --scopes "$scopes" --raw
}

seed_repository() {
  name="$1"
  gate_mode="$2"
  repo_path="fixture/$name"
  repo_status="$(curl -sS -o /dev/null -w '%{http_code}' -u "$admin_user:$password" -H 'Content-Type: application/json' \
    -d "{\"name\":\"$name\",\"auto_init\":false,\"default_branch\":\"main\"}" "$FORGEJO_URL/api/v1/user/repos")"
  if [ "$repo_status" != "201" ] && [ "$repo_status" != "409" ] && [ "$repo_status" != "422" ]; then
    echo "Unexpected repository creation status for $name: $repo_status" >&2
    exit 1
  fi
  for collaborator in "$service_user:admin" "$reviewer_user:write" "$bot_user:write"; do
    username="${collaborator%%:*}"
    permission="${collaborator##*:}"
    status="$(curl -sS -o /dev/null -w '%{http_code}' -X PUT -u "$admin_user:$password" -H 'Content-Type: application/json' \
      -d "{\"permission\":\"$permission\"}" "$FORGEJO_URL/api/v1/repos/$repo_path/collaborators/$username")"
    case "$status" in
      200|201|204) ;;
      *) echo "Failed to set collaborator $username permission on $repo_path ($status)" >&2; exit 1 ;;
    esac
  done
  work="$seed_dir/$name"
  git init -q -b main "$work"
  git -C "$work" remote add origin "$FORGEJO_URL/$repo_path.git"
  (cd "$FIXTURE_REPO" && tar cf - .) | (cd "$work" && tar xf -)
  if [ "$gate_mode" = "gate" ]; then
    rm -rf "$work/openspec/changes"
    mkdir -p "$work/openspec/changes"
    printf '# Gate repository has no active changes\n' > "$work/openspec/changes/README.md"
  fi
  git -C "$work" add -A
  GIT_AUTHOR_DATE='2026-12-16T12:00:00Z' GIT_COMMITTER_DATE='2026-12-16T12:00:00Z' \
    git -C "$work" -c user.name='Fixture Author' -c user.email='fixture@example.invalid' commit -qm "Seed compose fixture repository $name"
  SEED_REVISION="$(git -C "$work" rev-parse HEAD)"
  GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=http.extraHeader GIT_CONFIG_VALUE_0="Authorization: Basic $admin_auth" \
    git -C "$work" push -q origin HEAD:main
  protection_status="$(curl -sS -o /dev/null -w '%{http_code}' -u "$admin_user:$password" "$FORGEJO_URL/api/v1/repos/$repo_path/branch_protections/main")"
  if [ "$protection_status" != "200" ]; then
    protection_status="$(curl -sS -o /dev/null -w '%{http_code}' -u "$admin_user:$password" -H 'Content-Type: application/json' \
      -d '{"branch_name":"main","rule_name":"main","required_approvals":1,"apply_to_admins":true,"enable_push":false,"enable_status_check":true,"status_check_contexts":["ci/test"]}' \
      "$FORGEJO_URL/api/v1/repos/$repo_path/branch_protections")"
    if [ "$protection_status" != "201" ] && [ "$protection_status" != "200" ]; then
      echo "Failed to create branch protection on $repo_path ($protection_status)" >&2
      exit 1
    fi
  fi
  echo "Seeded $repo_path at $SEED_REVISION"
}

wait_for_forgejo
create_user "$admin_user"
create_user "$service_user"
create_user "$reviewer_user"
create_user "$bot_user"

service_token="$(generate_token "$service_user" compose-service "write:repository")"
bot_forgejo_token="$(generate_token "$bot_user" compose-bot "write:repository,write:issue")"

admin_auth="$(printf '%s:%s' "$admin_user" "$password" | base64 | tr -d '\n')"
service_auth="$(printf '%s:%s' "$service_user" "$service_token" | base64 | tr -d '\n')"

seed_dir="$(mktemp -d /tmp/compose-seed.XXXXXX)"
trap 'rm -rf "$seed_dir"' EXIT
seed_repository managed managed
managed_revision="$SEED_REVISION"
seed_repository gate gate
gate_revision="$SEED_REVISION"

mkdir -p "$STATE_DIR"
printf 'Basic %s\n' "$service_auth" > "$STATE_DIR/forgejo-authorization"
chmod 600 "$STATE_DIR/forgejo-authorization"
cat > "$STATE_DIR/seed.json" <<EOF
{"revision":"$managed_revision","gateRevision":"$gate_revision","repositoryUrl":"$FORGEJO_URL/fixture/managed.git","gateRepositoryUrl":"$FORGEJO_URL/fixture/gate.git","forgejoUrl":"$FORGEJO_URL","adminUser":"$admin_user","adminPassword":"$password","reviewerUser":"$reviewer_user","reviewerPassword":"$password","serviceUser":"$service_user","botUser":"$bot_user","botForgejoToken":"$bot_forgejo_token","projectId":"compose-probe","webhookSecret":"compose-webhook-secret-test"}
EOF
chmod 600 "$STATE_DIR/seed.json"
echo "Seeded compose repositories (managed=$managed_revision gate=$gate_revision)"
