#!/bin/sh
set -eu

STATE_DIR="${STATE_DIR:-/state}"
FORGEJO_URL="${FORGEJO_URL:-http://forgejo:3000}"
CONFIG="${GITEA_APP_INI:-/var/lib/gitea/custom/conf/app.ini}"
WORK_DIR="${GITEA_WORK_DIR:-/var/lib/gitea}"
secret='0123456789abcdef0123456789abcdef01234567'

i=0
while ! curl -fsS "$FORGEJO_URL/api/v1/version" >/dev/null 2>&1; do
  i=$((i + 1))
  if [ "$i" -ge 120 ]; then
    echo "Forgejo did not become ready for runner registration" >&2
    exit 1
  fi
  sleep 1
done

uuid="$(/usr/local/bin/forgejo forgejo-cli actions register --work-path "$WORK_DIR" --config "$CONFIG" --name compose-runner --scope fixture/managed --secret "$secret" | tr -d '\r\n ')"
if [ -z "$uuid" ]; then
  echo "Forgejo runner registration did not return a UUID" >&2
  exit 1
fi

mkdir -p "$STATE_DIR"
cat > "$STATE_DIR/runner.yml" <<EOF
runner:
  capacity: 1
  labels:
    - fixture:host
host:
  workdir_parent: /tmp/jobs
server:
  connections:
    forgejo:
      url: $FORGEJO_URL/
      uuid: $uuid
      token: $secret
EOF
chmod 600 "$STATE_DIR/runner.yml"
echo "Registered compose Forgejo runner $uuid"
