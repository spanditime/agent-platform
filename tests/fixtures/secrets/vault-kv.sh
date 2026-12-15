#!/usr/bin/env bash
set -euo pipefail
fixture_dir="$(mktemp -d /tmp/agent-platform-vault-fixture.XXXXXX)"
vault_port="$(node -e 'const net=require("net");const s=net.createServer();s.listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')"
control_port="$(node -e 'const net=require("net");const s=net.createServer();s.listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')"
cleanup() {
  kill "${control_pid:-}" "${vault_pid:-}" 2>/dev/null || true
  wait "${control_pid:-}" "${vault_pid:-}" 2>/dev/null || true
  if [[ -f "$fixture_dir/pgdata/postmaster.pid" ]]; then pg_ctl -D "$fixture_dir/pgdata" -m immediate stop >/dev/null 2>&1 || true; fi
  rm -rf "$fixture_dir"
}
trap cleanup EXIT
cat >"$fixture_dir/vault.mjs" <<'JS'
import http from 'node:http';
import fs from 'node:fs';
const root = process.argv[2];
const token = 'fixture-vault-token';
const versions = new Map();
const values = new Map();
const mode = () => { try { return fs.readFileSync(root + '/mode', 'utf8').trim(); } catch { return 'normal'; } };
const save = () => fs.writeFileSync(root + '/store.json', JSON.stringify({ versions: Object.fromEntries(versions), values: Object.fromEntries([...values].map(([k, v]) => [k, Object.fromEntries(v)])) }));
http.createServer(async (req, res) => {
  const currentMode = mode();
  if (currentMode === 'unavailable') { res.writeHead(503); res.end('down'); return; }
  if (currentMode === 'auth-deny' || req.headers['x-vault-token'] !== token) { res.writeHead(403); res.end('denied'); return; }
  const url = new URL(req.url, 'http://127.0.0.1');
  res.setHeader('content-type', 'application/json');
  if (req.method === 'POST' && url.pathname.startsWith('/v1/secret/data/')) {
    let body = ''; for await (const part of req) body += part;
    const parsed = JSON.parse(body);
    const next = (versions.get(url.pathname) || 0) + 1;
    versions.set(url.pathname, next);
    const bucket = values.get(url.pathname) || new Map();
    bucket.set(next, parsed.data?.value);
    values.set(url.pathname, bucket);
    save();
    const reported = currentMode === 'wrong-write-version' ? 99 : next;
    res.end(JSON.stringify({ data: { version: reported } }));
    return;
  }
  if (req.method === 'GET' && url.pathname.startsWith('/v1/secret/data/')) {
    const requested = Number(url.searchParams.get('version'));
    const actualVersion = versions.get(url.pathname) || requested;
    const metadataVersion = currentMode === 'wrong-version' ? requested + 1 : requested;
    const value = values.get(url.pathname)?.get(actualVersion);
    if (value === undefined) { res.writeHead(404); res.end('missing'); return; }
    res.end(JSON.stringify({ data: { data: { value }, metadata: { version: metadataVersion, destroyed: false } } }));
    return;
  }
  res.writeHead(404); res.end('not found');
}).listen(Number(process.argv[3]), '127.0.0.1');
JS
mkdir "$fixture_dir/vault"
printf 'normal' >"$fixture_dir/vault/mode"
node "$fixture_dir/vault.mjs" "$fixture_dir/vault" "$vault_port" >"$fixture_dir/vault.log" 2>&1 & vault_pid=$!
initdb -D "$fixture_dir/pgdata" --no-instructions --auth=trust >/dev/null
pg_ctl -D "$fixture_dir/pgdata" -o "-c listen_addresses='' -c unix_socket_directories=$fixture_dir -p 55437" -l "$fixture_dir/postgres.log" start >/dev/null
for migration in migrations/*.up.sql; do psql -X -h "$fixture_dir" -p 55437 -d postgres -v ON_ERROR_STOP=1 -f "$migration" >/dev/null; done
go build -o "$fixture_dir/control-plane" ./cmd/control-plane
export AP_DATABASE_URL="postgresql://localhost/postgres?host=$fixture_dir&port=55437"
export AP_LISTEN_ADDR="127.0.0.1:$control_port" AP_ADMIN_TOKEN=fixture-admin
export AP_CHATGPT_CREDENTIAL_KEY="$(head -c 32 /dev/urandom | base64 -w0)"
export AP_SECRET_BACKEND=vault AP_VAULT_ADDR="http://127.0.0.1:$vault_port" AP_VAULT_TOKEN=fixture-vault-token AP_VAULT_MOUNT=secret AP_VAULT_PATH_PREFIX=agent-platform
unset AP_INTEGRATION_TOKEN AP_FORGEJO_URL AP_FORGEJO_AUTHORIZATION AP_FORGEJO_AUTHORIZATION_FILE
"$fixture_dir/control-plane" >"$fixture_dir/control.log" 2>&1 & control_pid=$!
for _ in $(seq 1 50); do if curl -fsS "http://127.0.0.1:$control_port/readyz" >/dev/null 2>&1; then break; fi; sleep 0.1; done
api="http://127.0.0.1:$control_port/v1"
curl -fsS -X POST "$api/projects" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data "{\"id\":\"vault-project\",\"repositoryUrl\":\"file:///tmp/vault-project\",\"credentialRef\":\"none\",\"stableBranch\":\"main\",\"sourceRevision\":\"$(printf 'a%.0s' $(seq 1 40))\"}" >/dev/null
created="$(curl -sS -o "$fixture_dir/create.json" -w '%{http_code}' -X POST "$api/projects/vault-project/secrets" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"name":"external-api","value":"vault-fixture-secret-one"}')"
if [[ "$created" != 201 ]] || rg -Fq 'vault-fixture-secret-one' "$fixture_dir/create.json"; then echo "Vault secret create failed or leaked value: $created $(cat "$fixture_dir/create.json")" >&2; exit 1; fi
rotated="$(curl -sS -o "$fixture_dir/rotate.json" -w '%{http_code}' -X POST "$api/projects/vault-project/secrets/external-api/rotate" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"value":"vault-fixture-secret-two"}')"
if [[ "$rotated" != 200 ]] || [[ "$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).latestVersion)' "$fixture_dir/rotate.json")" != 2 ]]; then echo "Vault secret rotate failed: $rotated $(cat "$fixture_dir/rotate.json")" >&2; exit 1; fi
if [[ "$(psql -X -A -t -h "$fixture_dir" -p 55437 -d postgres -c "SELECT count(*) FROM secret_versions WHERE backend='vault' AND ciphertext IS NULL AND external_ref IS NOT NULL")" != "2" ]]; then echo 'Vault versions were not stored as external references without ciphertext' >&2; exit 1; fi
printf 'unavailable' >"$fixture_dir/vault/mode"
if [[ "$(curl -sS -o "$fixture_dir/fail.json" -w '%{http_code}' -X POST "$api/projects/vault-project/secrets/external-api/rotate" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"value":"should-not-store"}')" != 503 ]]; then echo 'Unavailable Vault did not fail closed: $(cat "$fixture_dir/fail.json")' >&2; exit 1; fi
if [[ "$(psql -X -A -t -h "$fixture_dir" -p 55437 -d postgres -c "SELECT latest_version FROM secrets WHERE project_id='vault-project' AND name='external-api'")" != 2 ]]; then echo 'Unavailable Vault changed secret version metadata' >&2; exit 1; fi
printf 'auth-deny' >"$fixture_dir/vault/mode"
if [[ "$(curl -sS -o "$fixture_dir/deny.json" -w '%{http_code}' -X POST "$api/projects/vault-project/secrets/external-api/rotate" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"value":"should-not-store"}')" != 503 ]]; then echo 'Vault authentication failure did not fail closed' >&2; exit 1; fi
printf 'wrong-write-version' >"$fixture_dir/vault/mode"
if [[ "$(curl -sS -o "$fixture_dir/wrong.json" -w '%{http_code}' -X POST "$api/projects/vault-project/secrets" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"name":"bad-version","value":"should-not-store"}')" != 409 ]] || ! rg -q 'secret_backend_version_mismatch' "$fixture_dir/wrong.json"; then echo "Vault version mismatch did not fail closed: $(cat "$fixture_dir/wrong.json")" >&2; exit 1; fi
if [[ "$(psql -X -A -t -h "$fixture_dir" -p 55437 -d postgres -c "SELECT count(*) FROM secrets WHERE name='bad-version'")" != 0 ]]; then echo 'Version mismatch persisted secret metadata' >&2; exit 1; fi
printf 'normal' >"$fixture_dir/vault/mode"
if [[ "$(curl -sS -o "$fixture_dir/rotate3.json" -w '%{http_code}' -X POST "$api/projects/vault-project/secrets/external-api/rotate" -H "Authorization: Bearer $AP_ADMIN_TOKEN" -H 'Content-Type: application/json' --data '{"value":"vault-fixture-secret-three"}')" != 200 ]]; then echo 'Vault did not recover after fixture failures' >&2; exit 1; fi
for secret_file in "$fixture_dir/control.log" "$fixture_dir/vault.log" "$fixture_dir/create.json" "$fixture_dir/rotate.json" "$fixture_dir/rotate3.json"; do
  if rg -Fq 'vault-fixture-secret' "$secret_file" || rg -Fq 'fixture-vault-token' "$secret_file"; then echo "Vault backend secret or token leaked into $secret_file" >&2; exit 1; fi
done
if psql -X -A -t -h "$fixture_dir" -p 55437 -d postgres -c "SELECT coalesce(string_agg(secret_name||'|'||action||'|'||target||'|'||outcome, ''), '') FROM secret_audit" | rg -Fq 'vault-fixture-secret'; then echo 'Vault secret leaked into audit' >&2; exit 1; fi
echo "Vault KV v2 fixture verified explicit backend selection: authenticated writes, version checks, fail-closed unavailable/auth/version-mismatch behavior, no ciphertext in PostgreSQL, and no value or backend token in logs/audit/responses"
