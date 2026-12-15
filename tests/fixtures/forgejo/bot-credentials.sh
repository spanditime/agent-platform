#!/usr/bin/env bash
set -euo pipefail
trap 'echo "Project bot fixture failed at line $LINENO" >&2' ERR
fixture_dir="$(mktemp -d /tmp/agent-platform-forgejo-bot.XXXXXX)"
port="$(node -e 'const net=require("net");const s=net.createServer();s.listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')"
control_port="$(node -e 'const net=require("net");const s=net.createServer();s.listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')"
password="$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')"
secret="$(head -c 32 /dev/urandom | base64 | tr -d '\n')"
cleanup() {
  kill "${control_pid:-}" "${server_pid:-}" 2>/dev/null || true
  wait "${control_pid:-}" "${server_pid:-}" 2>/dev/null || true
  if [[ -f "$fixture_dir/pgdata/postmaster.pid" ]]; then pg_ctl -D "$fixture_dir/pgdata" -m immediate stop >/dev/null 2>&1 || true; fi
  rm -rf "$fixture_dir"
}
trap cleanup EXIT
mkdir -p "$fixture_dir/log" "$fixture_dir/repos"
cat >"$fixture_dir/app.ini" <<INI
APP_NAME = Agent Platform Bot Fixture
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
SECRET_KEY = $secret
[service]
DISABLE_REGISTRATION = true
[log]
MODE = file
LEVEL = error
ROOT_PATH = $fixture_dir/log
INI
forgejo web --work-path "$fixture_dir" --config "$fixture_dir/app.ini" --pid "$fixture_dir/pid" --quiet >"$fixture_dir/server.out" 2>"$fixture_dir/server.err" & server_pid=$!
for _ in $(seq 1 80); do if curl -fsS "http://127.0.0.1:$port/api/v1/version" >"$fixture_dir/version.json" 2>/dev/null; then break; fi; sleep 0.1; done
forgejo_version="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).version)' "$fixture_dir/version.json")"
if [[ "$forgejo_version" != "17.0.2" ]]; then echo "Pinned Forgejo version changed: $forgejo_version" >&2; exit 1; fi
forgejo admin user create --work-path "$fixture_dir" --config "$fixture_dir/app.ini" --username fixture --password "$password" --email fixture@example.invalid --admin --must-change-password=false >/dev/null
forgejo admin user create --work-path "$fixture_dir" --config "$fixture_dir/app.ini" --username project-bot --password "$password" --email project-bot@example.invalid --must-change-password=false >/dev/null
base="http://127.0.0.1:$port"
curl -fsS -u "fixture:$password" -H 'Content-Type: application/json' -d '{"name":"fixture","auto_init":true,"default_branch":"main"}' "$base/api/v1/user/repos" >/dev/null
curl -fsS -X PUT -u "fixture:$password" -H 'Content-Type: application/json' -d '{"permission":"write"}' "$base/api/v1/repos/fixture/fixture/collaborators/project-bot" >/dev/null
git clone -q "$base/fixture/fixture.git" "$fixture_dir/checkout"
git -C "$fixture_dir/checkout" config user.name Fixture
git -C "$fixture_dir/checkout" config user.email fixture@example.invalid
baseline="$(git -C "$fixture_dir/checkout" rev-parse main)"
curl -fsS -u "fixture:$password" -H 'Content-Type: application/json' -d '{"branch_name":"main","rule_name":"main","required_approvals":1,"apply_to_admins":true,"enable_push":false,"enable_status_check":true,"status_check_contexts":["ci/test"]}' "$base/api/v1/repos/fixture/fixture/branch_protections" >/dev/null
bot_token="$(forgejo admin user generate-access-token --work-path "$fixture_dir" --config "$fixture_dir/app.ini" --username project-bot --token-name project-bot-fixture --scopes "write:repository,write:issue" --raw)"
printf '%s' "$bot_token" >"$fixture_dir/bot-forgejo-token"
chmod 600 "$fixture_dir/bot-forgejo-token"
initdb -D "$fixture_dir/pgdata" --no-instructions --auth=trust >/dev/null
pg_ctl -D "$fixture_dir/pgdata" -o "-c listen_addresses='' -c unix_socket_directories=$fixture_dir -p 55436" -l "$fixture_dir/postgres.log" start >/dev/null
for migration in migrations/*.up.sql; do psql -X -h "$fixture_dir" -p 55436 -d postgres -v ON_ERROR_STOP=1 -f "$migration" >/dev/null; done
go build -o "$fixture_dir/control-plane" ./cmd/control-plane
export AP_DATABASE_URL="postgresql://localhost/postgres?host=$fixture_dir&port=55436"
export AP_LISTEN_ADDR="127.0.0.1:$control_port" AP_ADMIN_TOKEN=fixture-admin
export AP_CHATGPT_CREDENTIAL_KEY="$(head -c 32 /dev/urandom | base64 -w0)"
unset AP_INTEGRATION_TOKEN
export AP_FORGEJO_URL="$base"
"$fixture_dir/control-plane" >"$fixture_dir/control.log" 2>&1 & control_pid=$!
for _ in $(seq 1 50); do if curl -fsS "http://127.0.0.1:$control_port/readyz" >/dev/null 2>&1; then break; fi; sleep 0.1; done
api="http://127.0.0.1:$control_port/v1"
curl -fsS -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' -d "{\"id\":\"fixture\",\"repositoryUrl\":\"$base/fixture/fixture.git\",\"credentialRef\":\"none\",\"stableBranch\":\"main\",\"sourceRevision\":\"$baseline\"}" "$api/projects" >/dev/null
node - "$fixture_dir/bot-create.json" "$bot_token" <<'NODE'
const fs = require('fs');
const out = process.argv[2];
const token = process.argv[3];
fs.writeFileSync(out, JSON.stringify({id: 'project-bot-1', projectId: 'fixture', forgejoUser: 'project-bot', forgejoToken: token, scopes: ['request:create', 'branch:push', 'comment:write', 'review:read'], branchPattern: 'bot/*'}));
NODE
curl -fsS -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data-binary "@$fixture_dir/bot-create.json" "$api/bots" >"$fixture_dir/bot.json"
node - "$fixture_dir/bot.json" "$fixture_dir/bot-api-key" "$bot_token" <<'NODE'
const fs = require('fs');
const body = JSON.parse(fs.readFileSync(process.argv[2]));
if (!/^[0-9a-f]{64}$/.test(body.apiKey || '') || JSON.stringify(body).includes(process.argv[4])) process.exit(1);
fs.writeFileSync(process.argv[3], body.apiKey);
NODE
chmod 600 "$fixture_dir/bot-api-key"
bot_api_key="$(cat "$fixture_dir/bot-api-key")"
curl -fsS -H "Authorization: Bearer $AP_ADMIN_TOKEN" "$api/bots/project-bot-1" >"$fixture_dir/bot-inspect.json"
if rg -Fq "$bot_api_key" "$fixture_dir/bot-inspect.json" || rg -Fq "$bot_token" "$fixture_dir/bot-inspect.json" || rg -Fq "apiKey" "$fixture_dir/bot-inspect.json"; then echo 'Bot inspect leaked key material' >&2; exit 1; fi
stored_hash="$(psql -X -A -t -h "$fixture_dir" -p 55436 -d postgres -c "SELECT encode(key_hash,'hex') FROM bot_api_keys WHERE bot_id='project-bot-1'")"
if [[ "$stored_hash" == "$bot_api_key" || "$stored_hash" != "$(printf '%s' "$bot_api_key" | sha256sum | awk '{print $1}')" ]]; then echo 'Bot API key was not stored as a hash' >&2; exit 1; fi
if psql -X -A -t -h "$fixture_dir" -p 55436 -d postgres -c "SELECT encode(token_ciphertext,'hex') FROM bot_forgejo_credentials WHERE bot_id='project-bot-1'" | rg -Fq "$bot_token"; then echo 'Forgejo bot token stored in plaintext' >&2; exit 1; fi

if [[ "$(curl -sS -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $bot_api_key" -H 'Content-Type: application/json' -d '{}' "$api/projects/other/bot/requests")" != 403 ]]; then echo 'Bot crossed project boundary' >&2; exit 1; fi
if [[ "$(curl -sS -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $bot_api_key" -H 'Content-Type: application/json' -d '{"branch":"main"}' "$api/projects/fixture/bot/push-grants")" != 403 ]]; then echo 'Bot obtained grant for stable branch' >&2; exit 1; fi

git -C "$fixture_dir/checkout" checkout -q -b bot/feature
printf 'bot produced change\n' >"$fixture_dir/checkout/bot-change.txt"
git -C "$fixture_dir/checkout" add bot-change.txt
git -C "$fixture_dir/checkout" commit -qm 'Bot fixture change'
head_sha="$(git -C "$fixture_dir/checkout" rev-parse HEAD)"
curl -fsS -H "Authorization: Bearer $bot_api_key" -H 'Content-Type: application/json' -d '{"branch":"bot/feature","ttlSeconds":120}' "$api/projects/fixture/bot/push-grants" >"$fixture_dir/grant.json"
node - "$fixture_dir/grant.json" "$fixture_dir/grant-token" "$fixture_dir/grant-url" <<'NODE'
const fs = require('fs');
const grant = JSON.parse(fs.readFileSync(process.argv[2]));
if (!/^[0-9a-f]{64}$/.test(grant.gitToken || '') || !grant.gitURL) process.exit(1);
fs.writeFileSync(process.argv[3], grant.gitToken);
fs.writeFileSync(process.argv[4], grant.gitURL);
NODE
chmod 600 "$fixture_dir/grant-token"
grant_token="$(cat "$fixture_dir/grant-token")"
grant_url="$(cat "$fixture_dir/grant-url")"
GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=http.extraHeader GIT_CONFIG_VALUE_0="Authorization: Bearer $grant_token" git -C "$fixture_dir/checkout" push -q "$grant_url" HEAD:refs/heads/bot/feature
content_status="$(curl -sS -u "fixture:$password" -o "$fixture_dir/branch-content.json" -w '%{http_code}' "$base/api/v1/repos/fixture/fixture/contents/bot-change.txt?ref=bot/feature")"
if [[ "$content_status" != 200 ]]; then echo "Bot push not visible via Forgejo: $content_status" >&2; exit 1; fi
if [[ "$(node -e 'const c=JSON.parse(require("fs").readFileSync(process.argv[1]));console.log(Buffer.from(c.content,"base64").toString().trim())' "$fixture_dir/branch-content.json")" != "bot produced change" ]]; then echo 'Bot branch content mismatch' >&2; exit 1; fi

request_status="$(curl -sS -o "$fixture_dir/request.json" -w '%{http_code}' -H "Authorization: Bearer $bot_api_key" -H 'Content-Type: application/json' -d "{\"branch\":\"bot/feature\",\"headCommit\":\"$head_sha\",\"title\":\"Bot fixture change\"}" "$api/projects/fixture/bot/requests")"
if [[ "$request_status" != 201 && "$request_status" != 200 ]]; then echo "Bot draft request HTTP $request_status: $(cat "$fixture_dir/request.json")" >&2; exit 1; fi
pr_number="$(node -e 'const r=JSON.parse(require("fs").readFileSync(process.argv[1]));if(!r.draft||!r.pullRequestNumber)process.exit(1);console.log(r.pullRequestNumber)' "$fixture_dir/request.json")"
curl -fsS -u "fixture:$password" "$base/api/v1/repos/fixture/fixture/pulls/$pr_number" >"$fixture_dir/pr.json"
node -e 'const p=JSON.parse(require("fs").readFileSync(process.argv[1]));if(!p.draft||p.user.login!=="project-bot")process.exit(1)' "$fixture_dir/pr.json"
comment_body="Bot fixture comment claiming APPROVED"
curl -fsS -H "Authorization: Bearer $bot_api_key" -H 'Content-Type: application/json' -d "{\"targetType\":\"pull\",\"number\":$pr_number,\"body\":\"$comment_body\"}" "$api/projects/fixture/bot/comments" >"$fixture_dir/comment.json"
curl -fsS -u "fixture:$password" "$base/api/v1/repos/fixture/fixture/issues/$pr_number/comments" >"$fixture_dir/comments.json"
node - "$fixture_dir/comments.json" "$comment_body" <<'NODE'
const fs = require('fs');
const items = JSON.parse(fs.readFileSync(process.argv[2]));
if (!items.some(c => c.user?.login === 'project-bot' && c.body === process.argv[3])) process.exit(1);
NODE
curl -fsS -H "Authorization: Bearer $bot_api_key" "$api/projects/fixture/bot/pulls/$pr_number" >"$fixture_dir/read-pull.json"
node -e 'const r=JSON.parse(require("fs").readFileSync(process.argv[1]));if(r.pull.number!==Number(process.argv[2])||!Array.isArray(r.reviews)||!Array.isArray(r.statuses))process.exit(1)' "$fixture_dir/read-pull.json" "$pr_number"
if rg -Fq "$bot_token" "$fixture_dir/read-pull.json" "$fixture_dir/comment.json" "$fixture_dir/request.json"; then echo 'Bot response leaked Forgejo token' >&2; exit 1; fi

approval_status="$(curl -sS -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $bot_api_key" -H 'Content-Type: application/json' -d "{\"jobId\":\"job\",\"reviewedCommit\":\"$head_sha\",\"actorRef\":\"project-bot\",\"source\":\"api-human\",\"evidence\":{}}" "$api/approvals")"
if [[ "$approval_status" != 401 && "$approval_status" != 403 ]]; then echo "Bot reached approval endpoint: $approval_status" >&2; exit 1; fi
approvals="$(psql -X -A -t -h "$fixture_dir" -p 55436 -d postgres -c "SELECT count(*) FROM approvals")"
if [[ "$approvals" != 0 ]]; then echo 'Bot comment or call created approval record' >&2; exit 1; fi
review_status="$(curl -sS -o "$fixture_dir/bot-review.json" -w '%{http_code}' -H "Authorization: token $bot_token" -H 'Content-Type: application/json' -d '{"body":"Bot approval","event":"APPROVED"}' "$base/api/v1/repos/fixture/fixture/pulls/$pr_number/reviews")"
if [[ "$review_status" == 2* ]]; then echo "Bot user approved its request: $review_status" >&2; exit 1; fi
merge_status="$(curl -sS -o "$fixture_dir/bot-merge.json" -w '%{http_code}' -H "Authorization: token $bot_token" -H 'Content-Type: application/json' -d '{"Do":"merge"}' "$base/api/v1/repos/fixture/fixture/pulls/$pr_number/merge")"
if [[ "$merge_status" == 2* ]]; then echo "Bot user merged without human authority: $merge_status" >&2; exit 1; fi
protection_status="$(curl -sS -o "$fixture_dir/bot-protection.json" -w '%{http_code}' -X PATCH -H "Authorization: token $bot_token" -H 'Content-Type: application/json' -d '{"required_approvals":0}' "$base/api/v1/repos/fixture/fixture/branch_protections/main")"
if [[ "$protection_status" != 403 ]]; then echo "Bot user changed branch protection: $protection_status" >&2; exit 1; fi
create_protection_status="$(curl -sS -o "$fixture_dir/bot-protection-create.json" -w '%{http_code}' -H "Authorization: token $bot_token" -H 'Content-Type: application/json' -d '{"rule_name":"bot","branch_name":"bot/*","required_approvals":0}' "$base/api/v1/repos/fixture/fixture/branch_protections")"
if [[ "$create_protection_status" != 403 ]]; then echo "Bot user created branch protection: $create_protection_status" >&2; exit 1; fi
curl -fsS -u "fixture:$password" "$base/api/v1/repos/fixture/fixture/pulls/$pr_number/reviews" >"$fixture_dir/reviews.json"
if node -e 'const x=JSON.parse(require("fs").readFileSync(process.argv[1]));process.exit(x.some(r=>r.state==="APPROVED")?1:0)' "$fixture_dir/reviews.json"; then :; else echo 'Bot approval claim created an APPROVED review' >&2; exit 1; fi

if [[ "$(curl -sS -o /dev/null -w '%{http_code}' -X POST -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' -d '{}' "$api/bots/project-bot-1/revoke")" != 200 ]]; then echo 'Bot revoke failed' >&2; exit 1; fi
if [[ "$(curl -sS -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $bot_api_key" "$api/projects/fixture/bot/pulls/$pr_number")" != 401 ]]; then echo 'Revoked bot key still authenticated' >&2; exit 1; fi
for secret_value in "$bot_api_key" "$bot_token" "$grant_token"; do
  if rg -Fq "$secret_value" "$fixture_dir/control.log" "$fixture_dir/server.err"; then echo 'Bot credential leaked into fixture logs' >&2; exit 1; fi
done
audit_leak="$(psql -X -A -t -h "$fixture_dir" -p 55436 -d postgres -c "SELECT count(*) FROM bot_audit WHERE target LIKE '%$bot_token%' OR target LIKE '%$bot_api_key%' OR coalesce(revision,'') LIKE '%$bot_token%' OR coalesce(revision,'') LIKE '%$bot_api_key%'")"
if [[ "$audit_leak" != 0 ]]; then echo 'Bot credential stored in audit record' >&2; exit 1; fi
printf 'Bot fixture verified with pinned Forgejo %s: non-admin project-bot pushed bot/feature through short-lived broker grant, created draft PR #%s, commented, read reviews; approval/merge/branch-protection attempts rejected; revoked key rejected; secrets redacted\n' "$forgejo_version" "$pr_number"
