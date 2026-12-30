#!/usr/bin/env bash
# 由 deploy.sh 傳到 VM 後以 sudo 執行。可重複執行，第一次與之後都一樣。
# 前半段只檢查，有問題就停，不會動到正在跑的版本。
set -euo pipefail
APP=/opt/schedule-go
SRC=$(dirname "$(readlink -f "$0")")
APPUSER=schedule-go
SECRETS=/etc/schedule-go/secrets
ENVFILE=$APP/.env

die() { echo "!! $*" >&2; exit 1; }
# envval <key>：讀 .env 的值（去掉引號與空白），沒有就是空字串
envval() { { grep -E "^[[:space:]]*(export[[:space:]]+)?$1[[:space:]]*=" $ENVFILE || true; } | tail -1 | cut -d= -f2- | sed 's/[[:space:]]#.*//' | tr -d "\"'[:space:]"; }

SYSTEMD=$(systemctl --version | awk 'NR==1{print $2}' | grep -oE '^[0-9]+')
[ "$SYSTEMD" -ge 250 ] || die "systemd 是 $SYSTEMD，加密存放密碼要 250 以上（Ubuntu 24.04+、Debian 12+、RHEL 9+）"
[ -f $ENVFILE ] || die "找不到 $ENVFILE，請先放好再重跑"
for k in APP_SECRET POSTGRES_PASSWORD TELEGRAM_BOT_TOKEN AUDIT_POSTGRES_PASSWORD AUDIT_TELEGRAM_BOT_TOKEN; do
  [ -z "$(envval $k)" ] || die "$ENVFILE 裡有明文的 $k。請刪掉那一行再重跑，密碼改用 sudo schedule-go-secrets 設定"
done

install -m 755 "$SRC/schedule-go-secrets" "$SRC/schedule-go-run" /usr/local/sbin/
if [ ! -f $SECRETS/APP_SECRET ] || [ ! -f $SECRETS/POSTGRES_PASSWORD ]; then
  [ -t 0 ] || die "還沒設定密碼。請在 VM 上執行 sudo schedule-go-secrets init，再重跑部署"
  echo "==> 第一次部署，設定密碼（輸入時不會顯示）"
  /usr/local/sbin/schedule-go-secrets init
fi

if [ -n "$(envval TELEGRAM_CHAT_ID)" ]; then
  [ -f $SECRETS/TELEGRAM_BOT_TOKEN ] || die ".env 有 TELEGRAM_CHAT_ID 但沒有 token。執行 sudo schedule-go-secrets set TELEGRAM_BOT_TOKEN，或把 TELEGRAM_CHAT_ID 清空"
else
  [ ! -f $SECRETS/TELEGRAM_BOT_TOKEN ] || die "有 Telegram token 但 .env 沒有 TELEGRAM_CHAT_ID。補上它，或執行 sudo schedule-go-secrets rm TELEGRAM_BOT_TOKEN"
  echo "** 沒有設定 Telegram，不會有任何通知"
fi

# 每日比對：DB 帳號與密碼都有才啟用，都沒有就先跳過，只設一半多半是漏了
audit=0
if [ -n "$(envval AUDIT_POSTGRES_USER)" ]; then audit=$((audit + 1)); fi
if [ -f $SECRETS/AUDIT_POSTGRES_PASSWORD ]; then audit=$((audit + 1)); fi
[ $audit != 1 ] || die "每日比對只設了一半：.env 要有 AUDIT_POSTGRES_USER，密碼用 sudo schedule-go-secrets init-audit 設定"
if [ $audit = 2 ]; then
  # bot 與聊天室沒另外設就共用主服務的，但總要有一組
  { [ -f $SECRETS/AUDIT_TELEGRAM_BOT_TOKEN ] || [ -f $SECRETS/TELEGRAM_BOT_TOKEN ]; } &&
    [ -n "$(envval AUDIT_TELEGRAM_CHAT_ID)$(envval TELEGRAM_CHAT_ID)" ] ||
    die "每日比對要靠 Telegram 通知，請先設定 TELEGRAM_BOT_TOKEN 與 TELEGRAM_CHAT_ID"
fi

if ! id $APPUSER >/dev/null 2>&1; then
  useradd --system --user-group --no-create-home --home-dir /nonexistent --shell "$(command -v nologin || echo /bin/false)" $APPUSER
fi

[ -f $APP/server ] && cp -f $APP/server $APP/server.prev   # 留舊版供手動回滾
install -m 755 "$SRC/server" "$SRC/migrate" "$SRC/admin" "$SRC/audit" $APP/
rm -rf $APP/web && mkdir -p $APP/web && cp -r "$SRC/web-dist" $APP/web/dist
# 程式與設定歸 root，服務只能讀；只有 logs/ 歸服務
mkdir -p $APP/logs
chown -R root:root $APP
chmod 755 $APP
chmod -R u=rwX,go=rX $APP/web
chown -R $APPUSER:$APPUSER $APP/logs
chmod 750 $APP/logs
chown root:$APPUSER $ENVFILE
chmod 640 $ENVFILE

for u in schedule-go.service schedule-go-audit.service schedule-go-audit.timer; do
  install -m 644 "$SRC/$u" /etc/systemd/system/$u
done
install -m 644 "$SRC/journald@schedule-go.conf" /etc/systemd/journald@schedule-go.conf
/usr/local/sbin/schedule-go-secrets sync   # 內含 daemon-reload
systemctl enable schedule-go >/dev/null

echo "==> migrate"
/usr/local/sbin/schedule-go-run migrate

echo "==> 重啟服務"
systemctl restart schedule-go

if [ $audit = 2 ]; then
  systemctl enable --now schedule-go-audit.timer
  echo "==> 每日比對已啟用"
else
  echo "** 還沒設定每日比對，DB 被改不會有人知道（設定方式見 README「每日比對」）"
fi

PORT=$(envval SERVER_PORT)
ok=0
for _ in $(seq 15); do
  curl -fsS "localhost:$PORT/healthz" >/dev/null 2>&1 && { ok=1; break; }
  sleep 1
done
[ $ok = 1 ] || die "healthz 沒過，看: journalctl --namespace=schedule-go -u schedule-go -n 50"
echo "==> 部署成功 (healthz OK)"

# 當場跑一次比對：唯讀帳號少了權限（比對多了新的表）之類的問題，不用等到明天才知道
if [ $audit = 2 ]; then
  echo "==> 試跑一次每日比對（會發一則 Telegram）"
  if ! systemctl start schedule-go-audit; then
    journalctl --namespace=schedule-go -u schedule-go-audit -n 5 --no-pager >&2 || true
    die "服務已部署好，但每日比對跑不起來。如果上面寫 permission denied，用 DB 管理員執行：
   GRANT SELECT ON users, passkeys, user_totps, recovery_codes, allowed_targets, tasks, task_groups, user_invites TO schedule_go_audit;
   然後 sudo systemctl start schedule-go-audit 再試"
  fi
  echo "==> 每日比對 OK"
fi
