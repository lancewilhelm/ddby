#!/usr/bin/env bash
set -euo pipefail
image=${1:-ddby:ci}
data=$(mktemp -d)
container=''
cleanup() {
  if [[ -n "$container" ]]; then docker rm -fv "$container" >/dev/null; fi
  # The bind mount only contains synthetic data created by this test.
  rm -rf "$data"
}
trap cleanup EXIT
chmod 777 "$data"
start() {
  container=$(docker run -d --user 99:100 -p 127.0.0.1::3001 -v "$data:/app/data" -e "DATABASE_PATH=/app/data/$1" "$image")
  url="http://$(docker port "$container" 3001/tcp)"
}
ready() {
  curl --retry 8 --retry-delay 1 --retry-all-errors -fsS "$url/api/health" >/dev/null || { docker logs "$container"; exit 1; }
}
check_balance() {
  ready
  curl -fsS "$url/api/overview" | grep -q '"netWorth":"250"'
}
start ledger.sqlite
ready
curl -fsS "$url/" | grep -q 'id="app"'
curl -fsS "$url/api/manual-accounts" -H 'Content-Type: application/json' \
  -d '{"name":"Cash","currency":"USD","balance":"250","accountType":"cash","included":true,"institution":"Wallet"}'
docker restart "$container" >/dev/null
url="http://$(docker port "$container" 3001/tcp)"
check_balance
docker exec "$container" /app/ddby backup /app/data/restore.sqlite
docker rm -fv "$container" >/dev/null
container=''
start restore.sqlite
check_balance
