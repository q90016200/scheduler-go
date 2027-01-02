#!/usr/bin/env bash
# 在暫存目錄起一套全新的 PostgreSQL + 服務，跑 regress.mjs，結束全部清掉。不會碰到 repo 的 .env 與資料庫。
# 需要：Chrome、PATH 上有 initdb/pg_ctl、已經 npm ci && npm run build
set -euo pipefail
root=${ROOT:-$(cd "$(dirname "$0")/../.." && pwd)}
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d /tmp/sg-e2e.XXXXXX) # 路徑要短：PostgreSQL 的 socket 路徑有長度上限
server=
cleanup() {
  [ -n "$server" ] && kill "$server" 2>/dev/null && wait "$server" 2>/dev/null || true
  pg_ctl -D "$tmp/pg" -m immediate stop >/dev/null 2>&1 || true
  rm -rf "$tmp"
}
trap cleanup EXIT
free_port() { node -e 'const s=require("net").createServer().listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})'; }

(cd "$root" && go build -o "$tmp/" ./cmd/migrate ./cmd/admin && go build -o "$tmp/server" .)
mkdir "$tmp/web" && ln -s "$root/web/dist" "$tmp/web/dist"

export POSTGRES_PORT SERVER_PORT
POSTGRES_PORT=$(free_port) SERVER_PORT=$(free_port)
initdb -D "$tmp/pg" -U postgres -A trust --locale=C -E UTF8 >/dev/null
pg_ctl -D "$tmp/pg" -o "-p $POSTGRES_PORT -k $tmp -c listen_addresses=127.0.0.1" -l "$tmp/pg.log" -w start >/dev/null
export APP_ENV=development LOG_LEVEL=error COOKIE_SECURE=false APP_SECRET=e2e-only-0123456789abcdef0123456789
export POSTGRES_HOST=127.0.0.1 POSTGRES_USER=postgres POSTGRES_PASSWORD=x POSTGRES_DATABASE=postgres
export TELEGRAM_BOT_TOKEN= TELEGRAM_CHAT_ID=
export WEBAUTHN_RP_ID=localhost WEBAUTHN_ORIGINS=http://localhost:$SERVER_PORT

cd "$tmp"
./migrate >migrate.log 2>&1 || { cat migrate.log; exit 1; }
echo 'Abcdef123456!' | ./admin create --admin boss >/dev/null
./server >server.log 2>&1 &
server=$!
for _ in $(seq 40); do curl -sf "localhost:$SERVER_PORT/healthz" >/dev/null && break; sleep .25; done
node "$here/regress.mjs" "http://localhost:$SERVER_PORT" || { tail -20 server.log; exit 1; }
