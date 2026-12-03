#!/usr/bin/env bash
set -euo pipefail
fixture_dir="$(mktemp -d /tmp/agent-platform-forgejo-runner.XXXXXX)"
port="$(node -e 'const s=require("net").createServer();s.listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')"
password="$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')"
secret="$(od -An -N20 -tx1 /dev/urandom | tr -d ' \n')"
cleanup() { kill "${mock_pid:-}" "${control_pid:-}" "${runner_pid:-}" "${server_pid:-}" 2>/dev/null || true; wait "${mock_pid:-}" "${control_pid:-}" "${runner_pid:-}" "${server_pid:-}" 2>/dev/null || true; if [[ -f "$fixture_dir/pgdata/postmaster.pid" ]]; then pg_ctl -D "$fixture_dir/pgdata" -m immediate stop >/dev/null 2>&1 || true; fi; rm -rf "$fixture_dir"; }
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
cp templates/managed-project/flake.nix templates/managed-project/flake.lock "$fixture_dir/checkout/"
mock_port="$(node -e 'const s=require("net").createServer();s.listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')"
cat > "$fixture_dir/checkout/opencode.json" <<JSON
{"\$schema":"https://opencode.ai/config.json","model":"local/coder","providers":{"local":{"name":"Local fixture","env":["LOCAL_API_KEY"],"package":"@opencode/ai/providers/openai-compatible","settings":{"baseURL":"http://127.0.0.1:$mock_port/v1"},"models":{"coder":{"name":"Fixture Coder","limit":{"context":8192,"output":1024}}}}}}
JSON
cat > "$fixture_dir/mock.mjs" <<'JS'
import http from 'node:http';
let sentTool=false,calls=0;
http.createServer(async(req,res)=>{
  if(req.url==='/v1/models') {res.setHeader('content-type','application/json');res.end(JSON.stringify({data:[{id:'coder',object:'model'}]}));return;}
  let body='';for await(const chunk of req)body+=chunk;
  const parsed=JSON.parse(body);calls++;
  const toolCall=parsed.tools?.length && !sentTool;if(toolCall)sentTool=true;
  const delta=toolCall?{role:'assistant',tool_calls:[{index:0,id:'call_1',type:'function',function:{name:'write',arguments:JSON.stringify({path:'agent-result.txt',content:'agent-produced\n'})}}]}:{role:'assistant',content:'Done.'};
  const chunk=(delta,finish_reason)=>({id:'chatcmpl-fixture-'+calls,object:'chat.completion.chunk',created:Math.floor(Date.now()/1000),model:'coder',choices:[{index:0,delta,finish_reason}]});
  res.setHeader('content-type','text/event-stream');res.write('data: '+JSON.stringify(chunk(delta,null))+'\n\n');res.write('data: '+JSON.stringify(chunk({},toolCall?'tool_calls':'stop'))+'\n\n');res.end('data: [DONE]\n\n');
}).listen(Number(process.argv[2]),'127.0.0.1');
JS
node "$fixture_dir/mock.mjs" "$mock_port" >"$fixture_dir/mock.out" 2>"$fixture_dir/mock.err" & mock_pid=$!
git -C "$fixture_dir/checkout" add .forgejo/workflows/ci.yml flake.nix flake.lock opencode.json
git -C "$fixture_dir/checkout" commit -qm 'Add trusted fixture workflow'
git -C "$fixture_dir/checkout" push -q "http://fixture:$password@127.0.0.1:$port/fixture/fixture.git" main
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
curl -fsS -u "fixture:$password" -H 'Content-Type: application/json' -d '{"branch_name":"main","rule_name":"main","required_approvals":1,"apply_to_admins":true,"enable_status_check":true,"status_check_contexts":["ci / test (pull_request)"]}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/branch_protections" >/dev/null
initdb -D "$fixture_dir/pgdata" --no-instructions --auth=trust >/dev/null
pg_ctl -D "$fixture_dir/pgdata" -o "-c listen_addresses='' -c unix_socket_directories=$fixture_dir -p 55435" -l "$fixture_dir/postgres.log" start >/dev/null
psql -X -h "$fixture_dir" -p 55435 -d postgres -v ON_ERROR_STOP=1 -f migrations/000001_bootstrap.up.sql >/dev/null
go build -o "$fixture_dir/control-plane" ./cmd/control-plane
go build -o "$fixture_dir/agent-worker" ./cmd/agent-worker
control_port="$(node -e 'const s=require("net").createServer();s.listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')"
export AP_DATABASE_URL="postgresql://localhost/postgres?host=$fixture_dir&port=55435"
export AP_LISTEN_ADDR="127.0.0.1:$control_port" AP_ADMIN_TOKEN=fixture-admin AP_WORKER_TOKEN=fixture-worker
unset AP_INTEGRATION_TOKEN
export AP_FORGEJO_URL="http://127.0.0.1:$port" AP_FORGEJO_AUTHORIZATION="Basic $(printf 'fixture:%s' "$password" | base64 -w0)" AP_FORGEJO_CI_CONTEXT='ci / test (pull_request)'
"$fixture_dir/control-plane" >"$fixture_dir/control.log" 2>&1 & control_pid=$!
for _ in $(seq 1 50); do if curl -fsS "http://127.0.0.1:$control_port/readyz" >/dev/null 2>&1; then break; fi; sleep 0.1; done
api="http://127.0.0.1:$control_port/v1"
curl -fsS -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' -d "{\"id\":\"fixture\",\"repositoryUrl\":\"http://127.0.0.1:$port/fixture/fixture.git\",\"credentialRef\":\"none\",\"stableBranch\":\"main\",\"sourceRevision\":\"$baseline\"}" "$api/projects" >/dev/null
curl -fsS -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' -d "{\"id\":\"delivery\",\"revision\":1,\"sourceCommit\":\"$baseline\",\"bootstrap\":true,\"definition\":{\"id\":\"delivery\",\"revision\":1,\"projectId\":\"fixture\",\"scope\":\"Trusted fixture task\"}}" "$api/projects/fixture/tasks" >"$fixture_dir/task.json"
job_id="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).jobId)' "$fixture_dir/task.json")"
AP_CONTROL_PLANE_URL="http://127.0.0.1:$control_port" AP_WORKER_ID=fixture-worker AP_EXECUTION_PROFILE=disposable-fixture AP_WORKER_MODEL=local/coder AP_AGENT_LOCAL_API_KEY=fixture-only AP_WORKER_PUSH_URL="http://fixture:$password@127.0.0.1:$port/fixture/fixture.git" "$fixture_dir/agent-worker" >"$fixture_dir/worker.out" 2>"$fixture_dir/worker.err" || { cat "$fixture_dir/worker.err" >&2; exit 1; }
head_sha="$(psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT result->>'headCommit' FROM attempts WHERE job_id='$job_id' AND state='completed'")"
if [[ ! "$head_sha" =~ ^[0-9a-f]{40}$ ]]; then cat "$fixture_dir/worker.err" >&2;echo "Worker did not capture a commit: $head_sha" >&2;exit 1;fi
version="$(psql -X -A -t -h "$fixture_dir" -p 55435 -d postgres -c "SELECT result->>'executableVersion' FROM attempts WHERE job_id='$job_id'")"
if [[ "$version" != 2.4.1 ]]; then echo "Expected OpenCode 2.4.1, got $version" >&2;exit 1;fi
curl -fsS -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' -d "{\"branch\":\"ap-$job_id\",\"headCommit\":\"$head_sha\",\"title\":\"Fixture PR\"}" "$api/jobs/$job_id/publish" >"$fixture_dir/pr.json"
pr_number="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).pullRequestNumber)' "$fixture_dir/pr.json")"
kill "$control_pid";wait "$control_pid" 2>/dev/null || true
"$fixture_dir/control-plane" >"$fixture_dir/control-restart.log" 2>&1 & control_pid=$!
for _ in $(seq 1 50); do if curl -fsS "http://127.0.0.1:$control_port/readyz" >/dev/null 2>&1; then break; fi; sleep 0.1; done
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
