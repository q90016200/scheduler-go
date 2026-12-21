#!/usr/bin/env bash
# 由 deploy.sh 傳到 VM 後以 sudo 執行。可重複執行，第一次與之後都一樣。
set -euo pipefail
APP=/opt/schedule-go
SRC=$(dirname "$(readlink -f "$0")")
APPUSER=${SUDO_USER:-root}   # 用 ssh 登入的使用者來跑服務

mkdir -p $APP/logs
[ -f $APP/.env ] || { echo "找不到 $APP/.env，請先放好再重跑"; exit 1; }

[ -f $APP/server ] && cp -f $APP/server $APP/server.prev   # 留舊版供手動回滾
install -m 755 $SRC/server $SRC/migrate $SRC/admin $APP/
rm -rf $APP/web && mkdir -p $APP/web && cp -r $SRC/web-dist $APP/web/dist
chown -R $APPUSER: $APP
chmod 600 $APP/.env

sed "s/__USER__/$APPUSER/" $SRC/schedule-go.service >/etc/systemd/system/schedule-go.service
install -m 644 $SRC/journald@schedule-go.conf /etc/systemd/journald@schedule-go.conf
systemctl daemon-reload
systemctl enable schedule-go >/dev/null

echo "==> migrate"
(cd $APP && sudo -u $APPUSER ./migrate)

echo "==> 重啟服務"
systemctl restart schedule-go

PORT=$(grep -E '^SERVER_PORT=' $APP/.env | cut -d= -f2 | tr -d '"[:space:]')
for _ in $(seq 15); do
  curl -fsS "localhost:$PORT/healthz" >/dev/null 2>&1 && { echo "==> 部署成功 (healthz OK)"; exit 0; }
  sleep 1
done
echo "!! healthz 沒過，看: journalctl --namespace=schedule-go -u schedule-go -n 50"
exit 1
