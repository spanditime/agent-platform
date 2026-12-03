#!/usr/bin/env bash
set -euo pipefail
fixture_dir="$(mktemp -d /tmp/agent-platform-opencode-success.XXXXXX)"
cleanup() { kill "${server_pid:-}" 2>/dev/null || true; wait "${server_pid:-}" 2>/dev/null || true; rm -rf "$fixture_dir"; }
trap cleanup EXIT
cat > "$fixture_dir/server.mjs" <<'JS'
import http from 'node:http';
import fs from 'node:fs';
const root=process.argv[2];
let calls=0,sentTool=false;
http.createServer(async(req,res)=>{
  if(req.url==='/v1/models') {res.setHeader('content-type','application/json');res.end(JSON.stringify({data:[{id:'coder',object:'model'}]}));return;}
  let body='';for await(const chunk of req)body+=chunk;
  const parsed=JSON.parse(body);
  fs.writeFileSync(root+'/request-'+(++calls)+'.json',JSON.stringify({path:req.url,stream:parsed.stream,tools:parsed.tools?.map(x=>x.function?.name),write:parsed.tools?.find(x=>x.function?.name==='write'),messages:parsed.messages?.map(x=>x.role)}));
  const toolCall=parsed.tools?.length && !sentTool;
  if(toolCall)sentTool=true;
  const delta=toolCall ? {role:'assistant',tool_calls:[{index:0,id:'call_1',type:'function',function:{name:'write',arguments:JSON.stringify({path:'agent-result.txt',content:'agent-produced\n'})}}]} : {role:'assistant',content:'Done.'};
  const chunk=(delta,finish_reason)=>({id:'chatcmpl-fixture-'+calls,object:'chat.completion.chunk',created:Math.floor(Date.now()/1000),model:'coder',choices:[{index:0,delta,finish_reason}]});
  res.setHeader('content-type','text/event-stream');res.write('data: '+JSON.stringify(chunk(delta,null))+'\n\n');res.write('data: '+JSON.stringify(chunk({},toolCall?'tool_calls':'stop'))+'\n\n');res.end('data: [DONE]\n\n');
}).listen(39125,'127.0.0.1');
JS
cat > "$fixture_dir/opencode.json" <<'JSON'
{
  "$schema": "https://opencode.ai/config.json",
  "model": "local/coder",
  "providers": {"local":{"name":"Local fixture","env":["LOCAL_API_KEY"],"package":"@opencode/ai/providers/openai-compatible","settings":{"baseURL":"http://127.0.0.1:39125/v1"},"models":{"coder":{"name":"Fixture Coder","limit":{"context":8192,"output":1024}}}}}
}
JSON
node "$fixture_dir/server.mjs" "$fixture_dir" & server_pid=$!
mkdir "$fixture_dir/home"
cd "$fixture_dir"
set +e
HOME="$fixture_dir/home" XDG_CONFIG_HOME="$fixture_dir/home/config" XDG_DATA_HOME="$fixture_dir/home/data" XDG_CACHE_HOME="$fixture_dir/home/cache" LOCAL_API_KEY=fixture-only timeout 30s nix develop path:/home/spanditime/repos/agent-platform/templates/managed-project --command opencode run --standalone --format json --model local/coder 'Create agent-result.txt' >"$fixture_dir/events.jsonl" 2>"$fixture_dir/agent.err"
status=$?
set -e
printf 'OpenCode fixture exit %s, provider calls %s\n' "$status" "$(ls "$fixture_dir"/request-*.json 2>/dev/null | wc -l)"
for file in "$fixture_dir"/request-*.json; do cat "$file"; printf '\n'; done
cat "$fixture_dir/events.jsonl"
cat "$fixture_dir/agent.err" >&2
if [[ "$status" != 0 || ! -f "$fixture_dir/agent-result.txt" ]]; then exit 1; fi
