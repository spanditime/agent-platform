#!/usr/bin/env bash
set -euo pipefail
fixture_dir="$(mktemp -d /tmp/agent-platform-forgejo.XXXXXX)"
port="$(node -e 'const net=require("net");const s=net.createServer();s.listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')"
password="$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')"
secret="$(head -c 32 /dev/urandom | base64 | tr -d '\n')"
cleanup() { if [[ -n "${server_pid:-}" ]]; then kill "$server_pid" 2>/dev/null || true; wait "$server_pid" 2>/dev/null || true; fi; rm -rf "$fixture_dir"; }
trap cleanup EXIT
mkdir -p "$fixture_dir/log" "$fixture_dir/repos"
cat > "$fixture_dir/app.ini" <<INI
APP_NAME = Agent Platform Fixture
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
forgejo web --work-path "$fixture_dir" --config "$fixture_dir/app.ini" --pid "$fixture_dir/pid" --quiet >"$fixture_dir/stdout" 2>"$fixture_dir/stderr" & server_pid=$!
for _ in $(seq 1 60); do if curl -fsS "http://127.0.0.1:$port/api/v1/version" >"$fixture_dir/version.json" 2>/dev/null; then break; fi; sleep 1; done
if [[ ! -s "$fixture_dir/version.json" ]]; then cat "$fixture_dir/stderr"; exit 1; fi
forgejo admin user create --work-path "$fixture_dir" --config "$fixture_dir/app.ini" --username fixture --password "$password" --email fixture@example.invalid --admin --must-change-password=false >/dev/null
printf 'Forgejo version endpoint: '; cat "$fixture_dir/version.json"; printf '\n'
curl -fsS -u "fixture:$password" -H 'Content-Type: application/json' -d '{"name":"fixture","auto_init":true,"default_branch":"main"}' "http://127.0.0.1:$port/api/v1/user/repos" >"$fixture_dir/repo.json"
printf 'Repository created: '; node -e 'const r=JSON.parse(require("fs").readFileSync(process.argv[1])); console.log(r.full_name,r.default_branch)' "$fixture_dir/repo.json"
curl -fsS "http://127.0.0.1:$port/swagger.v1.json" >"$fixture_dir/swagger.json"
node -e 'const s=JSON.parse(require("fs").readFileSync(process.argv[1])); for(const p of Object.keys(s.paths).filter(p=>/pulls|branch_protections|statuses|reviews/.test(p)).slice(0,40)) console.log(p,Object.keys(s.paths[p]).join(","))' "$fixture_dir/swagger.json"

node - "$fixture_dir/swagger.json" <<'NODE'
const fs=require('fs');const spec=JSON.parse(fs.readFileSync(process.argv[2]));for(const [path,method] of [['/repos/{owner}/{repo}/pulls','post'],['/repos/{owner}/{repo}/branch_protections','post'],['/repos/{owner}/{repo}/pulls/{index}/reviews','post'],['/repos/{owner}/{repo}/statuses/{sha}','post']]) {const op=spec.paths[path][method];const body=op.parameters.find(p=>p.in==='body');const ref=body?.schema?.$ref;console.log(path,ref,ref?Object.keys(spec.definitions[ref.split('/').pop()]?.properties??{}):[])}
NODE

repo_dir="$fixture_dir/checkout"
git clone -q "http://127.0.0.1:$port/fixture/fixture.git" "$repo_dir"
git -C "$repo_dir" config user.name Fixture
git -C "$repo_dir" config user.email fixture@example.invalid
git -C "$repo_dir" checkout -q -b feature
printf 'fixture\n' > "$repo_dir/feature.txt"
git -C "$repo_dir" add feature.txt
git -C "$repo_dir" commit -qm 'Fixture change'
git -C "$repo_dir" push -q "http://fixture:$password@127.0.0.1:$port/fixture/fixture.git" feature
head_sha="$(git -C "$repo_dir" rev-parse HEAD)"
curl -fsS -u "fixture:$password" -H 'Content-Type: application/json' -d '{"branch_name":"main","rule_name":"main","required_approvals":1,"apply_to_admins":true,"enable_status_check":true,"status_check_contexts":["ci/test"]}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/branch_protections" > "$fixture_dir/protection.json"
printf 'Protection: '; node -e 'const p=JSON.parse(require("fs").readFileSync(process.argv[1]));console.log(p.branch_name,p.required_approvals,p.enable_status_check,p.status_check_contexts)' "$fixture_dir/protection.json"
curl -fsS -u "fixture:$password" -H 'Content-Type: application/json' -d '{"base":"main","head":"feature","title":"WIP: fixture PR"}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/pulls" > "$fixture_dir/pr.json"
printf 'PR: '; node -e 'const p=JSON.parse(require("fs").readFileSync(process.argv[1]));console.log(p.number,p.title,p.is_draft,p.draft,p.mergeable,Object.keys(p).filter(k=>/draft|merge|review|status/.test(k)))' "$fixture_dir/pr.json"
merge_status="$(curl -sS -o "$fixture_dir/merge.json" -w '%{http_code}' -u "fixture:$password" -H 'Content-Type: application/json' -d '{"Do":"merge"}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/pulls/1/merge")"
[[ "$merge_status" == 405 ]] || exit 1
printf 'Merge attempt HTTP before approval/checks: %s ' "$merge_status"; cat "$fixture_dir/merge.json"; printf '\n'
curl -fsS -X PATCH -u "fixture:$password" -H 'Content-Type: application/json' -d '{"title":"Ready fixture PR"}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/pulls/1" > "$fixture_dir/ready.json"
node -e 'const p=JSON.parse(require("fs").readFileSync(process.argv[1]));console.log("Draft after title update:",p.draft)' "$fixture_dir/ready.json"
forgejo admin user create --work-path "$fixture_dir" --config "$fixture_dir/app.ini" --username reviewer --password "$password" --email reviewer@example.invalid --must-change-password=false >/dev/null
review_status="$(curl -sS -o "$fixture_dir/review.json" -w '%{http_code}' -u "reviewer:$password" -H 'Content-Type: application/json' -d '{"body":"fixture approval","event":"APPROVED"}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/pulls/1/reviews")"
printf 'Review HTTP: %s\n' "$review_status"
node -e 'const r=JSON.parse(require("fs").readFileSync(process.argv[1]));console.log("Review fields:",r.state,r.commit_id,r.reviewer?.login)' "$fixture_dir/review.json"
status_status="$(curl -sS -o "$fixture_dir/status.json" -w '%{http_code}' -u "fixture:$password" -H 'Content-Type: application/json' -d '{"context":"ci/test","description":"fixture check","state":"success"}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/statuses/$head_sha")"
printf 'Status HTTP: %s\n' "$status_status"
git -C "$repo_dir" checkout -q main
git -C "$repo_dir" checkout -q -b feature2
printf 'normal fixture\n' > "$repo_dir/normal.txt"
git -C "$repo_dir" add normal.txt
git -C "$repo_dir" commit -qm 'Normal fixture change'
git -C "$repo_dir" push -q "http://fixture:$password@127.0.0.1:$port/fixture/fixture.git" feature2
normal_sha="$(git -C "$repo_dir" rev-parse HEAD)"
curl -fsS -u "fixture:$password" -H 'Content-Type: application/json' -d '{"base":"main","head":"feature2","title":"Normal fixture PR"}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/pulls" > "$fixture_dir/normal-pr.json"
printf 'Normal PR: '; node -e 'const p=JSON.parse(require("fs").readFileSync(process.argv[1]));console.log(p.number,p.draft,p.mergeable)' "$fixture_dir/normal-pr.json"
normal_merge_status="$(curl -sS -o "$fixture_dir/normal-merge.json" -w '%{http_code}' -u "fixture:$password" -H 'Content-Type: application/json' -d '{"Do":"merge"}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/pulls/2/merge")"
[[ "$normal_merge_status" == 405 ]] || exit 1
printf 'Normal PR merge before approval/checks HTTP: %s ' "$normal_merge_status"; cat "$fixture_dir/normal-merge.json"; printf '\n'
curl -fsS -u "reviewer:$password" -H 'Content-Type: application/json' -d '{"body":"fixture approval","event":"APPROVED"}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/pulls/2/reviews" > "$fixture_dir/normal-review.json"
normal_merge_status="$(curl -sS -o "$fixture_dir/normal-merge-after-review.json" -w '%{http_code}' -u "fixture:$password" -H 'Content-Type: application/json' -d '{"Do":"merge"}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/pulls/2/merge")"
printf 'Normal PR merge after review, before check HTTP: %s ' "$normal_merge_status"; cat "$fixture_dir/normal-merge-after-review.json"; printf '\n'
curl -fsS -u "fixture:$password" -H 'Content-Type: application/json' -d '{"context":"ci/test","description":"fixture check","state":"success"}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/statuses/$normal_sha" > "$fixture_dir/normal-status.json"
printf 'Normal PR check status: '; node -e 'const s=JSON.parse(require("fs").readFileSync(process.argv[1]));console.log(s.state,s.context)' "$fixture_dir/normal-status.json"
curl -fsS -u "fixture:$password" "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/statuses/$normal_sha" > "$fixture_dir/status-list.json"
node -e 'const x=JSON.parse(require("fs").readFileSync(process.argv[1]));console.log("Status list:",x.map(s=>[s.status,s.context,s.creator?.login]))' "$fixture_dir/status-list.json"
git -C "$repo_dir" checkout -q main
git -C "$repo_dir" checkout -q -b feature3
printf 'approval fixture\n' > "$repo_dir/approval.txt"
git -C "$repo_dir" add approval.txt
git -C "$repo_dir" commit -qm 'Approval fixture change'
git -C "$repo_dir" push -q "http://fixture:$password@127.0.0.1:$port/fixture/fixture.git" feature3
approval_sha="$(git -C "$repo_dir" rev-parse HEAD)"
curl -fsS -u "fixture:$password" -H 'Content-Type: application/json' -d '{"base":"main","head":"feature3","title":"Approval fixture PR"}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/pulls" > "$fixture_dir/approval-pr.json"
curl -fsS -u "fixture:$password" -H 'Content-Type: application/json' -d '{"context":"ci/test","description":"fixture check","state":"success"}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/statuses/$approval_sha" > "$fixture_dir/approval-status.json"
approval_merge_status="$(curl -sS -o "$fixture_dir/approval-merge.json" -w '%{http_code}' -u "fixture:$password" -H 'Content-Type: application/json' -d '{"Do":"merge"}' "http://127.0.0.1:$port/api/v1/repos/fixture/fixture/pulls/3/merge")"
[[ "$approval_merge_status" == 405 ]] || exit 1
printf 'PR with passing check but no approval merge HTTP: %s ' "$approval_merge_status"; cat "$fixture_dir/approval-merge.json"; printf '\n'
git -C "$repo_dir" checkout -q main
git -C "$repo_dir" checkout -q -b feature4
printf 'adapter fixture\n' > "$repo_dir/adapter.txt"
git -C "$repo_dir" add adapter.txt
git -C "$repo_dir" commit -qm 'Adapter fixture change'
git -C "$repo_dir" push -q "http://fixture:$password@127.0.0.1:$port/fixture/fixture.git" feature4
new_head="$(git -C "$repo_dir" rev-parse HEAD)"
AP_TEST_FORGEJO_URL="http://127.0.0.1:$port" AP_TEST_FORGEJO_AUTHORIZATION="Basic $(printf 'fixture:%s' "$password" | base64 -w0)" AP_TEST_FORGEJO_HEAD="$normal_sha" AP_TEST_FORGEJO_NEW_HEAD="$new_head" go test ./internal/adapters/forgejo -run TestPinnedForgejoFixture -count=1 -v
