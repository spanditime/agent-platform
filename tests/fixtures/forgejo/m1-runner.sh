#!/usr/bin/env bash
set -euo pipefail
trap 'echo "M1 fixture failed at line $LINENO" >&2' ERR
fixture_dir="$(mktemp -d /tmp/agent-platform-forgejo-runner.XXXXXX)"
mkdir -p "$fixture_dir/bin"
install -m 755 tests/fixtures/isolation/fake-sbx.sh "$fixture_dir/bin/sbx"
export PATH="$fixture_dir/bin:$PATH"
export AP_FAKE_SBX_STATE="$fixture_dir/sbx-state"
port="$(node -e 'const s=require("net").createServer();s.listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')"
password="$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')"
secret="$(od -An -N20 -tx1 /dev/urandom | tr -d ' \n')"
cleanup() { kill "${mock_pid:-}" "${control_pid:-}" "${runner_pid:-}" "${server_pid:-}" "${worker_pid:-}" 2>/dev/null || true; wait "${mock_pid:-}" "${control_pid:-}" "${runner_pid:-}" "${server_pid:-}" "${worker_pid:-}" 2>/dev/null || true; if [[ -f "$fixture_dir/pgdata/postmaster.pid" ]]; then pg_ctl -D "$fixture_dir/pgdata" -m immediate stop >/dev/null 2>&1 || true; fi; rm -rf "$fixture_dir"; }
trap cleanup EXIT
mkdir -p "$fixture_dir/log" "$fixture_dir/repos"
cat > "$fixture_dir/app.ini" <<INI
APP_NAME = Agent Platform CI Fixture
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
[actions]
ENABLED = true
INI
forgejo web --work-path "$fixture_dir" --config "$fixture_dir/app.ini" --pid "$fixture_dir/pid" --quiet >"$fixture_dir/server.out" 2>"$fixture_dir/server.err" & server_pid=$!
for _ in $(seq 1 60); do if curl -fsS "http://127.0.0.1:$port/api/v1/version" >/dev/null 2>&1; then break; fi; sleep 0.1; done
forgejo admin user create --work-path "$fixture_dir" --config "$fixture_dir/app.ini" --username fixture --password "$password" --email fixture@example.invalid --admin --must-change-password=false >/dev/null
forgejo admin user create --work-path "$fixture_dir" --config "$fixture_dir/app.ini" --username agent-service --password "$password" --email agent-service@example.invalid --must-change-password=false >/dev/null
curl -fsS -u "fixture:$password" -H 'Content-Type: application/json' -d '{"name":"fixture","auto_init":true,"default_branch":"main"}' "http://127.0.0.1:$port/api/v1/user/repos" >/dev/null
git clone -q "http://127.0.0.1:$port/fixture/fixture.git" "$fixture_dir/checkout"
git -C "$fixture_dir/checkout" config user.name Fixture
git -C "$fixture_dir/checkout" config user.email fixture@example.invalid
mkdir -p "$fixture_dir/checkout/.forgejo/workflows"
cat > "$fixture_dir/checkout/.forgejo/workflows/ci.yml" <<'YAML'
name: ci
on: [push, pull_request]
jobs:
  test:
    runs-on: fixture
    steps:
      - run: echo 'independent fixture CI passed'
YAML
cp templates/managed-project/flake.nix templates/managed-project/flake.lock templates/managed-project/project.yaml "$fixture_dir/checkout/"
git -C "$fixture_dir/checkout" add project.yaml
git -C "$fixture_dir/checkout" add .forgejo/workflows/ci.yml flake.nix flake.lock
git -C "$fixture_dir/checkout" commit -qm 'Add trusted fixture workflow'
git -C "$fixture_dir/checkout" push -q "http://fixture:$password@127.0.0.1:$port/fixture/fixture.git" main
curl -fsS -X PUT -u "fixture:$password" -H 'Content-Type: application/json' -d '{"permission":"admin"}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/collaborators/agent-service" >/dev/null
forgejo admin user generate-access-token --work-path "$fixture_dir" --config "$fixture_dir/app.ini" --username agent-service --token-name m1-fixture --scopes write:repository --raw >"$fixture_dir/service-token"
chmod 600 "$fixture_dir/service-token"
printf 'Basic %s\n' "$(printf 'agent-service:%s' "$(cat "$fixture_dir/service-token")" | base64 -w0)" >"$fixture_dir/forgejo-authorization"
chmod 600 "$fixture_dir/forgejo-authorization"
printf 'header = "Authorization: %s"\n' "$(cat "$fixture_dir/forgejo-authorization")" >"$fixture_dir/curl-auth.conf"
chmod 600 "$fixture_dir/curl-auth.conf"
uuid="$(forgejo forgejo-cli actions register --work-path "$fixture_dir" --config "$fixture_dir/app.ini" --name fixture-runner --scope fixture/fixture --secret "$secret")"
cat > "$fixture_dir/runner.yml" <<YAML
runner:
  capacity: 1
  labels:
    - fixture:host
host:
  workdir_parent: $fixture_dir/jobs
server:
  connections:
    forgejo:
      url: http://127.0.0.1:$port/
      uuid: $uuid
      token: $secret
YAML
forgejo-runner -c "$fixture_dir/runner.yml" daemon >"$fixture_dir/runner.out" 2>"$fixture_dir/runner.err" & runner_pid=$!
baseline="$(git -C "$fixture_dir/checkout" rev-parse main)"
curl -fsS -u "fixture:$password" -H 'Content-Type: application/json' -d '{"branch_name":"main","rule_name":"main","required_approvals":1,"apply_to_admins":true,"enable_push":false,"enable_status_check":true,"status_check_contexts":["ci / test (pull_request)"]}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/branch_protections" >/dev/null
# Verify the repository-scoped service identity directly against the pinned Forgejo.
service_version="$(curl -fsS "http://127.0.0.1:$port/api/v1/version" | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>console.log(JSON.parse(s).version))')"
if [[ "$service_version" != 17.0.2 ]]; then echo "Pinned Forgejo version changed: $service_version" >&2; exit 1; fi
service_identity="$(curl -fsS -u "agent-service:$password" "http://127.0.0.1:$port/api/v1/user" | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>{const u=JSON.parse(s);console.log(u.login+"|"+u.is_admin)})')"
if [[ "$service_identity" != 'agent-service|false' ]]; then echo "Unexpected service identity: $service_identity" >&2; exit 1; fi
admin_status="$(curl -sS --config "$fixture_dir/curl-auth.conf" -o /dev/null -w '%{http_code}' "http://127.0.0.1:$port/api/v1/admin/users")"
if [[ "$admin_status" != 403 ]]; then echo "Service token reached site administration: $admin_status" >&2; exit 1; fi
service_git() {
  GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=http.extraHeader GIT_CONFIG_VALUE_0="Authorization: $(cat "$fixture_dir/forgejo-authorization")" git "$@"
}
service_git clone -q "http://127.0.0.1:$port/fixture/fixture.git" "$fixture_dir/service-checkout"
service_git -C "$fixture_dir/service-checkout" fetch -q origin
service_git -C "$fixture_dir/service-checkout" pull -q --ff-only
service_git -C "$fixture_dir/service-checkout" checkout -q -b service-check
printf 'service identity\n' > "$fixture_dir/service-checkout/service-check.txt"
git -C "$fixture_dir/service-checkout" -c user.name='Agent Platform Service' -c user.email='agent-service@example.invalid' add service-check.txt
git -C "$fixture_dir/service-checkout" -c user.name='Agent Platform Service' -c user.email='agent-service@example.invalid' commit -qm 'Service identity check'
service_git -C "$fixture_dir/service-checkout" push -q origin service-check
if service_git -C "$fixture_dir/service-checkout" push -q origin HEAD:refs/heads/main 2>"$fixture_dir/protected-push.err"; then
  echo 'Service user bypassed protected main' >&2; exit 1
fi
service_pr_status="$(curl -sS --config "$fixture_dir/curl-auth.conf" -o "$fixture_dir/service-pr.json" -w '%{http_code}' -H 'Content-Type: application/json' -d '{"base":"main","head":"service-check","title":"Service identity check"}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/pulls")"
if [[ "$service_pr_status" != 201 ]]; then echo "Service user PR API HTTP $service_pr_status" >&2; exit 1; fi
printf 'Service user %s verified with pinned Forgejo %s: clone/fetch/pull/push, protected main rejected, PR API HTTP %s\n' "$service_identity" "$service_version" "$service_pr_status"
initdb -D "$fixture_dir/pgdata" --no-instructions --auth=trust >/dev/null
pg_ctl -D "$fixture_dir/pgdata" -o "-c listen_addresses='' -c unix_socket_directories=$fixture_dir -p 55435" -l "$fixture_dir/postgres.log" start >/dev/null
for migration in migrations/*.up.sql; do psql -X -h "$fixture_dir" -p 55435 -d postgres -v ON_ERROR_STOP=1 -f "$migration" >/dev/null; done
go build -o "$fixture_dir/control-plane" ./cmd/control-plane
go build -o "$fixture_dir/agent-worker" ./cmd/agent-worker
control_port="$(node -e 'const s=require("net").createServer();s.listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')"
export AP_DATABASE_URL="postgresql://localhost/postgres?host=$fixture_dir&port=55435"
export AP_LISTEN_ADDR="127.0.0.1:$control_port" AP_ADMIN_TOKEN=fixture-admin
export AP_CHATGPT_CREDENTIAL_KEY="$(head -c 32 /dev/urandom | base64 -w0)"
unset AP_INTEGRATION_TOKEN
export AP_FORGEJO_URL="http://127.0.0.1:$port" AP_FORGEJO_AUTHORIZATION_FILE="$fixture_dir/forgejo-authorization" AP_FORGEJO_CI_CONTEXT='ci / test (pull_request)'
export AP_FORGEJO_COMMIT_NAME='Agent Platform Service' AP_FORGEJO_COMMIT_EMAIL='agent-service@example.invalid'
mock_port="$(node -e 'const s=require("net").createServer();s.listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')"
cat >"$fixture_dir/mock.mjs" <<'JS'
import http from 'node:http';
import fs from 'node:fs';
let stage = 0;
http.createServer(async(req,res)=>{
  if(req.url!=='/chat/completions'||req.headers.authorization!=='Bearer fixture-provider-key'){res.writeHead(401);res.end();return;}
  fs.appendFileSync(process.argv[2],req.url+'\n');
  let body='';for await(const part of req)body+=part;
  const parsed=JSON.parse(body);
  if(parsed.model!=='fixture-coder'||parsed.stream!==true){res.writeHead(400);res.end();return;}
  let delta={role:'assistant',content:'Done.'};let toolCall=false;
  if(parsed.tools?.length){
    if(stage===0){stage=1;toolCall=true;delta={role:'assistant',tool_calls:[{index:0,id:'call_1',type:'function',function:{name:'write',arguments:JSON.stringify({path:'agent-result.txt',content:'agent-produced\n'})}}]};}
    else if(stage===1){stage=2;toolCall=true;delta={role:'assistant',tool_calls:[{index:0,id:'call_2',type:'function',function:{name:'shell',arguments:JSON.stringify({command:'git add -A && git commit -qm "Agent change"'})}}]};}
  }
  const chunk=(delta,finish_reason)=>({id:'chatcmpl-m1',object:'chat.completion.chunk',created:Math.floor(Date.now()/1000),model:'fixture-coder',choices:[{index:0,delta,finish_reason}]});
  res.setHeader('content-type','text/event-stream');res.write('data: '+JSON.stringify(chunk(delta,null))+'\n\n');res.write('data: '+JSON.stringify(chunk({},toolCall?'tool_calls':'stop'))+'\n\n');res.end('data: [DONE]\n\n');
}).listen(Number(process.argv[3]),'127.0.0.1');
JS
node "$fixture_dir/mock.mjs" "$fixture_dir/provider.calls" "$mock_port" >"$fixture_dir/mock.log" 2>&1 & mock_pid=$!
"$fixture_dir/control-plane" >"$fixture_dir/control.log" 2>&1 & control_pid=$!
for _ in $(seq 1 50); do if curl -fsS "http://127.0.0.1:$control_port/readyz" >/dev/null 2>&1; then break; fi; sleep 0.1; done
api="http://127.0.0.1:$control_port/v1"
node scripts/fixture-agent-policy.mjs fixture "http://127.0.0.1:$port/fixture/fixture.git" "$baseline" "$fixture_dir/project.json"
curl -fsS -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data-binary @"$fixture_dir/project.json" "$api/projects" >/dev/null
curl -fsS -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' -d "{\"id\":\"delivery\",\"revision\":1,\"sourceCommit\":\"$baseline\",\"bootstrap\":true,\"definition\":{\"id\":\"delivery\",\"revision\":1,\"projectId\":\"fixture\",\"scope\":\"Create agent-result.txt containing agent-produced\",\"workloadKind\":\"development\"}}" "$api/projects/fixture/tasks" >"$fixture_dir/task.json"
job_id="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).jobId)' "$fixture_dir/task.json")"
curl -fsS -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' -d "{\"id\":\"fixture-provider\",\"baseUrl\":\"http://127.0.0.1:$mock_port\",\"apiKey\":\"fixture-provider-key\",\"enabled\":true}" "$api/providers" >/dev/null
curl -fsS -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' -d '{"id":"fixture-model","providerId":"fixture-provider","modelSlug":"fixture-coder","enabled":true,"capabilities":["coding","tool-use","structured-output"]}' "$api/models" >/dev/null
curl -fsS -X PUT -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' -d '{"modelId":"fixture-model"}' "$api/projects/fixture/models/development" >/dev/null
curl -fsS -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' -d '{}' "$api/workers" >"$fixture_dir/worker.json"
worker_id="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).id)' "$fixture_dir/worker.json")"
worker_token="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).workerToken)' "$fixture_dir/worker.json")"
install -m 600 /dev/null "$fixture_dir/worker-token"
printf '%s\n' "$worker_token" > "$fixture_dir/worker-token"
AP_CONTROL_PLANE_URL="http://127.0.0.1:$control_port" AP_WORKER_ID="$worker_id" AP_EXECUTION_PROFILE=disposable-fixture AP_WORKER_TOKEN_FILE="$fixture_dir/worker-token" timeout 180s "$fixture_dir/agent-worker" >"$fixture_dir/worker.log" 2>&1 &
worker_pid=$!
for _ in $(seq 1 100); do
  registered_capability="$(psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT capabilities->>'runtime' FROM workers WHERE id='$worker_id'")"
  if [[ "$registered_capability" == "opencode" ]]; then break; fi
  sleep 0.1
done
if [[ "$registered_capability" != "opencode" ]]; then cat "$fixture_dir/worker.log" "$fixture_dir/control.log" >&2; echo 'Worker did not register capabilities while pending' >&2; exit 1; fi
sleep 0.3
if ! kill -0 "$worker_pid" 2>/dev/null; then cat "$fixture_dir/worker.log" "$fixture_dir/control.log" >&2; echo 'Pending worker exited instead of waiting for activation' >&2; exit 1; fi
pending_attempts="$(psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT count(*) FROM attempts WHERE worker_id='$worker_id'")"
if [[ "$pending_attempts" != "0" ]]; then echo 'Pending worker claimed before activation' >&2; exit 1; fi
curl -fsS -X POST -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' -d '{}' "$api/workers/$worker_id/active" >/dev/null
wait "$worker_pid" || { cat "$fixture_dir/worker.log" "$fixture_dir/control.log" >&2; exit 1; }
worker_pid=""
attempt_id="$(psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT id FROM attempts WHERE job_id='$job_id' AND state='completed'")"
head_sha="$(psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT result->>'headCommit' FROM attempts WHERE id='$attempt_id'")"
if [[ -z "$attempt_id" || ! "$head_sha" =~ ^[0-9a-f]{40}$ ]]; then cat "$fixture_dir/worker.log" >&2; echo 'Worker did not complete with a commit' >&2; exit 1; fi
git -C "$fixture_dir/checkout" fetch -q "http://fixture:$password@127.0.0.1:$port/fixture/fixture.git" "refs/heads/ap-$job_id"
if [[ "$(git -C "$fixture_dir/checkout" rev-parse FETCH_HEAD)" != "$head_sha" ]]; then echo 'Worker pushed head mismatch' >&2; exit 1; fi
if [[ "$(git -C "$fixture_dir/checkout" show "FETCH_HEAD:agent-result.txt")" != 'agent-produced' ]]; then echo 'Worker branch lacks agent edit' >&2; exit 1; fi
if [[ "$(git -C "$fixture_dir/checkout" show -s --format='%an <%ae>|%cn <%ce>' FETCH_HEAD)" != 'Agent Platform Service <agent-service@example.invalid>|Agent Platform Service <agent-service@example.invalid>' ]]; then echo 'Worker commit identity mismatch' >&2; exit 1; fi
for secret in "$worker_token" "$(cat "$fixture_dir/service-token")" fixture-provider-key; do
  if rg -Fq "$secret" "$fixture_dir/worker.log" "$fixture_dir/control.log"; then echo 'Credential leaked into M1 logs' >&2; exit 1; fi
  if psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT coalesce(string_agg(result::text, ''), '') FROM attempts" | rg -Fq "$secret"; then echo 'Credential leaked into M1 attempt result' >&2; exit 1; fi
  if git -C "$fixture_dir/checkout" config --local --list | rg -Fq "$secret"; then echo 'Credential leaked into Git config' >&2; exit 1; fi
done
protection_status="$(curl -sS --config "$fixture_dir/curl-auth.conf" -o "$fixture_dir/service-protection.json" -w '%{http_code}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/branch_protections/main")"
if [[ "$protection_status" != 200 ]]; then echo "Service branch protection lookup HTTP $protection_status: $(cat "$fixture_dir/service-protection.json")" >&2; fi
wrong_head_status="$(curl -sS -o "$fixture_dir/wrong-head.json" -w '%{http_code}' -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' -d "{\"branch\":\"ap-$job_id\",\"headCommit\":\"$baseline\",\"title\":\"Wrong head\"}" "$api/jobs/$job_id/publish")"
if [[ "$wrong_head_status" != 409 ]]; then echo "Wrong head publication status $wrong_head_status" >&2; exit 1; fi
publish_status="$(curl -sS -o "$fixture_dir/pr.json" -w '%{http_code}' -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' -d "{\"branch\":\"ap-$job_id\",\"headCommit\":\"$head_sha\",\"title\":\"Fixture PR\"}" "$api/jobs/$job_id/publish")"
if [[ "$publish_status" != 2* ]]; then echo "Publish HTTP $publish_status: $(cat "$fixture_dir/pr.json")" >&2; exit 1; fi
pr_number="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).pullRequestNumber)' "$fixture_dir/pr.json")"
repeat_status="$(curl -sS -o "$fixture_dir/pr-repeat.json" -w '%{http_code}' -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' -d "{\"branch\":\"ap-$job_id\",\"headCommit\":\"$head_sha\",\"title\":\"Fixture PR\"}" "$api/jobs/$job_id/publish")"
if [[ "$repeat_status" != 200 || "$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).pullRequestNumber)' "$fixture_dir/pr-repeat.json")" != "$pr_number" ]]; then echo 'Publication was not idempotent' >&2; exit 1; fi
kill "$control_pid";wait "$control_pid" 2>/dev/null || true
"$fixture_dir/control-plane" >"$fixture_dir/control-restart.log" 2>&1 & control_pid=$!
for _ in $(seq 1 50); do if curl -fsS "http://127.0.0.1:$control_port/readyz" >/dev/null 2>&1; then break; fi; sleep 0.1; done
restart_publish="$(curl -sS -o "$fixture_dir/pr-restart.json" -w '%{http_code}' -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' -d "{\"branch\":\"ap-$job_id\",\"headCommit\":\"$head_sha\",\"title\":\"Fixture PR\"}" "$api/jobs/$job_id/publish")"
if [[ "$restart_publish" != 200 || "$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).pullRequestNumber)' "$fixture_dir/pr-restart.json")" != "$pr_number" ]]; then echo 'Publication changed after restart' >&2; exit 1; fi
status=''
for _ in $(seq 1 100); do
  curl -fsS -u "fixture:$password" "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/statuses/$head_sha" >"$fixture_dir/statuses.json"
  status="$(node -e 'const x=JSON.parse(require("fs").readFileSync(process.argv[1]));console.log(x.map(s=>s.context+":"+s.status+":"+(s.creator?.login??"")).join("\n"))' "$fixture_dir/statuses.json")"
  if [[ "$status" == *'ci / test (pull_request):success'* ]]; then break; fi
  sleep 0.2
done
if [[ "$status" != *'ci / test (pull_request):success'* ]]; then cat "$fixture_dir/runner.err" "$fixture_dir/runner.out" >&2; echo "No passing PR Actions status: $status" >&2; exit 1; fi
printf 'Observed independent Forgejo Actions status: %s\n' "$status"
node -e 'const x=JSON.parse(require("fs").readFileSync(process.argv[1]));console.log("Status evidence:",x.map(s=>({id:s.id,status:s.status,context:s.context,creator:s.creator,target_url:s.target_url,created_at:s.created_at})))' "$fixture_dir/statuses.json"
curl -fsS -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' -d '{}' "$api/jobs/$job_id/reconcile" >"$fixture_dir/before-approval.json"
node -e 'const x=JSON.parse(require("fs").readFileSync(process.argv[1]));if(x.integrationState!=="awaiting_approval")process.exit(1)' "$fixture_dir/before-approval.json"
forgejo admin user create --work-path "$fixture_dir" --config "$fixture_dir/app.ini" --username reviewer --password "$password" --email reviewer@example.invalid --must-change-password=false >/dev/null
curl -fsS -X PUT -u "fixture:$password" -H 'Content-Type: application/json' -d '{"permission":"write"}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/collaborators/reviewer" >/dev/null
curl -fsS -u "fixture:$password" -X PATCH -H 'Content-Type: application/json' -d '{"title":"Ready fixture PR"}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/pulls/$pr_number" >/dev/null
premature_merge="$(curl -sS --config "$fixture_dir/curl-auth.conf" -o "$fixture_dir/premature-merge.json" -w '%{http_code}' -H 'Content-Type: application/json' -d '{"Do":"merge"}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/pulls/$pr_number/merge")"
if [[ "$premature_merge" == 2* ]]; then echo 'Service user merged without review' >&2; exit 1; fi
curl -fsS -u "reviewer:$password" -H 'Content-Type: application/json' -d '{"body":"fixture approval","event":"APPROVED"}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/pulls/$pr_number/reviews" >/dev/null
echo 'Forgejo reviewer approval created'
curl -fsS -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' -d "{\"jobId\":\"$job_id\",\"reviewedCommit\":\"$head_sha\",\"actorRef\":\"reviewer\",\"source\":\"api-human\",\"evidence\":{}}" "$api/approvals" >/dev/null
curl -fsS -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' -d '{}' "$api/jobs/$job_id/reconcile" >"$fixture_dir/approved.json"
node -e 'const x=JSON.parse(require("fs").readFileSync(process.argv[1]));if(x.integrationState!=="approved")process.exit(1)' "$fixture_dir/approved.json"
merge_status="$(curl -sS -o "$fixture_dir/merge-response.json" -w '%{http_code}' -u "fixture:$password" -H 'Content-Type: application/json' -d '{"Do":"merge"}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/pulls/$pr_number/merge")"
if [[ "$merge_status" != 2* ]]; then echo "Forgejo merge HTTP $merge_status: $(cat "$fixture_dir/merge-response.json")" >&2; exit 1; fi
curl -fsS -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' -d '{}' "$api/jobs/$job_id/reconcile" >"$fixture_dir/merged.json"
curl -fsS -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' -d '{}' "$api/jobs/$job_id/reconcile" >"$fixture_dir/merged-again.json"
node -e 'for(const p of process.argv.slice(1)){const x=JSON.parse(require("fs").readFileSync(p));if(x.integrationState!=="merged")process.exit(1)}' "$fixture_dir/merged.json" "$fixture_dir/merged-again.json"
count="$(psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT count(*) FROM validation_runs WHERE job_id='$job_id'")"
if [[ "$count" != 1 ]]; then echo "Expected one validation record, found $count" >&2; exit 1; fi
echo 'API-only delivery reached observed merge after restart, independent Actions check and human review; duplicate reconciliation was idempotent'
worker_id="$(psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT worker_id FROM attempts WHERE id='$attempt_id'")"
fencing_token="$(psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT fencing_token FROM attempts WHERE id='$attempt_id'")"
model_id="$(psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT model_id FROM attempts WHERE id='$attempt_id'")"
model_revision="$(psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT model_revision FROM attempts WHERE id='$attempt_id'")"
mapping_revision="$(psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT mapping_revision FROM attempts WHERE id='$attempt_id'")"
open_code_version="$(psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT coalesce(result->'captured'->>'executableVersion', result->>'executableVersion') FROM attempts WHERE id='$attempt_id'")"
merged_commit="$(psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT merged_commit FROM pull_request_links WHERE job_id='$job_id'")"
integration_state="$(psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT integration_state FROM jobs WHERE id='$job_id'")"
review_id="$(psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT id FROM approvals WHERE job_id='$job_id' ORDER BY observed_at DESC LIMIT 1")"
printf 'M1 evidence: project=fixture source=%s taskRevision=1 job=%s worker=%s attempt=%s fencing=%s model=%s modelRevision=%s mappingRevision=%s openCode=%s forgejo=%s serviceUser=agent-service head=%s pr=%s ci="ci / test (pull_request):success" approval=%s mergedCommit=%s state=%s\n' "$baseline" "$job_id" "$worker_id" "$attempt_id" "$fencing_token" "$model_id" "$model_revision" "$mapping_revision" "$open_code_version" "$service_version" "$head_sha" "$pr_number" "$review_id" "$merged_commit" "$integration_state"
