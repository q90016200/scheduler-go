#!/usr/bin/env bash
# 用法：./deploy.sh user@vm [amd64|arm64]
# 本機編譯 → 傳到 VM → VM 上安裝、migrate、重啟。第一次與之後都是同一個指令。
# VM 上要先有 /opt/schedule-go/.env（腳本不會傳 .env）；密碼不放 .env，第一次部署時會請你輸入。
set -euo pipefail
HOST=${1:?用法: ./deploy.sh user@vm [amd64|arm64]}
ARCH=${2:-amd64}
cd "$(dirname "$0")"

(cd web && npm ci && npm run build)

STAGE=$(mktemp -d)
trap 'rm -rf "$STAGE"' EXIT
for t in server:. migrate:./cmd/migrate admin:./cmd/admin audit:./cmd/audit; do
  CGO_ENABLED=0 GOOS=linux GOARCH=$ARCH go build -trimpath -ldflags="-s -w" -o "$STAGE/${t%%:*}" "${t#*:}"
done
cp -r web/dist "$STAGE/web-dist"
cp deploy/* "$STAGE/"

# 放在登入者的家目錄，不放 /tmp：這裡的東西會用 root 執行，不能讓 VM 上其他帳號先佔住路徑
rsync -az --delete "$STAGE/" "$HOST:.schedule-go-deploy/"
ssh -t "$HOST" 'sudo bash .schedule-go-deploy/remote.sh; rc=$?; rm -rf .schedule-go-deploy; exit $rc'
