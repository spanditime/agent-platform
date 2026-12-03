#!/usr/bin/env bash
set -euo pipefail
: "${OPENCODE_BIN:?set OPENCODE_BIN to the project-flake executable}"
fixture_dir="$(mktemp -d /tmp/agent-platform-opencode.XXXXXX)"
cleanup() {
  kill "${agent_pid:-}" "${server_pid:-}" 2>/dev/null || true
  wait "${agent_pid:-}" "${server_pid:-}" 2>/dev/null || true
  rm -rf "$fixture_dir"
}
trap cleanup EXIT
cat > "$fixture_dir/server.mjs" <<'JS'
import http from 'node:http';
import fs from 'node:fs';
const marker = process.argv[2];
http.createServer((req, res) => {
  if (req.url === '/v1/models') {
    res.setHeader('content-type', 'application/json');
    res.end(JSON.stringify({data: [{id: 'coder', object: 'model'}]}));
    return;
  }
  fs.writeFileSync(marker, `${req.method} ${req.url}`);
  // Hold the response open until the agent is terminated.
}).listen(39123, '127.0.0.1');
JS
cat > "$fixture_dir/opencode.json" <<'JSON'
{
  "$schema": "https://opencode.ai/config.json",
  "model": "local/coder",
  "providers": {
    "local": {
      "name": "Local fixture",
      "env": ["LOCAL_API_KEY"],
      "package": "@opencode/ai/providers/openai-compatible",
      "settings": {"baseURL": "http://127.0.0.1:39123/v1"},
      "models": {"coder": {"name": "Fixture Coder", "limit": {"context": 8192, "output": 1024}}}
    }
  }
}
JSON
node "$fixture_dir/server.mjs" "$fixture_dir/request" & server_pid=$!
cd "$fixture_dir"
mkdir -p home
HOME="$fixture_dir/home" XDG_CONFIG_HOME="$fixture_dir/home/config" XDG_DATA_HOME="$fixture_dir/home/data" XDG_CACHE_HOME="$fixture_dir/home/cache" LOCAL_API_KEY=fixture-only "$OPENCODE_BIN" run --standalone --format json --model local/coder 'Respond with one word' >"$fixture_dir/events.jsonl" 2>"$fixture_dir/agent.err" & agent_pid=$!
for _ in $(seq 1 80); do
  if [[ -f "$fixture_dir/request" ]]; then break; fi
  if ! kill -0 "$agent_pid" 2>/dev/null; then break; fi
  sleep 0.1
done
if [[ ! -f "$fixture_dir/request" ]]; then
  echo 'No local provider request' >&2
  cat "$fixture_dir/events.jsonl" "$fixture_dir/agent.err" >&2
  exit 1
fi
printf 'Provider request: '; cat "$fixture_dir/request"; printf '\n'
kill -TERM "$agent_pid"
for _ in $(seq 1 50); do
  if ! kill -0 "$agent_pid" 2>/dev/null; then break; fi
  sleep 0.1
done
if kill -0 "$agent_pid" 2>/dev/null; then echo 'OpenCode did not exit after SIGTERM' >&2; exit 1; fi
set +e
wait "$agent_pid"
exit_status=$?
set -e
printf 'OpenCode after SIGTERM: exit %s\n' "$exit_status"
