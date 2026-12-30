## Demo

<https://q90016200.github.io/scheduler-go/>：只有前端、資料是假的，不會真的執行或儲存。本機看：`cd web && npm run build:demo && npx vite preview`。

## 畫面

**總覽**
![總覽](docs/images/dashboard.png)

**任務**（左側群組、勾選後可批量刪除）
![任務列表](docs/images/tasks.png)

**新增任務**

<img src="docs/images/task-new.png" alt="新增任務" width="720">

**執行紀錄**
![執行紀錄](docs/images/executions.png)

**請求簽名**（群組編輯，只有管理員看得到簽名欄位）

<img src="docs/images/signing.png" alt="簽名設定" width="480">

## 請求簽名

HTTP 任務送出前可加上 HMAC-SHA256 / SHA512 簽名（gRPC 不支援）。任務有三種選擇：**跟群組**（預設，密鑰由管理員在群組設定）、**自己設**、**不簽名**。

- 簽名內容可用代號 `{{timestamp}}`（unix 秒）、`{{method}}`、`{{path}}`（含 query）、`{{body}}`（GET 為空）；header 的值另外可用 `{{signature}}`。
- 每次嘗試（含重試）重新簽。密鑰以 `APP_SECRET` 推導的金鑰加密存 DB，畫面只顯示 `******`；換 `APP_SECRET` 要重填。
- 刪除群組後，原本「跟群組」的任務不再簽名。

## 專案資料夾結構
```plaintext
schdule-go/
├── cmd/
│   ├── admin/              # 伺服器端管理工具：建立使用者/管理員、邀請連結、重設 2FA (go run ./cmd/admin create --admin <name>)
│   │   └── main.go
│   ├── audit/              # 每日比對：DB 被偷改時發 Telegram（VM 部署用，見「每日比對」）
│   └── migrate/            # 資料庫遷移工具 (go run cmd/migrate/migrate.go)
│       └── migrate.go
├── config/                 # 配置檔案和初始化
│   ├── config.go
│   └── audit.go            # 每日比對的設定
├── deploy/                 # VM 部署：systemd 設定、remote.sh、密碼工具 schedule-go-secrets、audit-role.sql
├── docker/                 # 本地開發用 docker-compose（postgres）
│   ├── docker-compose.yaml
│   └── postgres/
├── internal/               # 私有應用程式邏輯
│   ├── app/                # 依賴組裝 (AppServices)
│   │   └── app_services.go
│   ├── database/           # 資料庫連線和初始化
│   │   └── database.go
│   ├── controllers/        # 控制器層（處理 API 請求）
│   │   ├── auth_controller.go
│   │   ├── user_controller.go           # 使用者管理控制器
│   │   ├── task_controller.go           # 任務與群組管理控制器
│   │   ├── task_execution_log_controller.go # 任務執行紀錄與（全站/單一任務）儀表板控制器
│   │   └── notify_controller.go         # 回報通知管道是否已設定（不回傳憑證本身）
│   ├── models/             # 資料結構和資料庫模型
│   │   ├── user.go
│   │   ├── task.go                # 任務、群組模型
│   │   ├── task_execution_log.go  # 任務執行紀錄模型
│   │   └── validation.go          # 註冊 Task 的結構層級驗證（ValidateTaskMethod）
│   ├── services/           # 業務邏輯層，直接操作 *gorm.DB（無獨立的 repositories 層）
│   │   ├── auth_service.go
│   │   ├── user_service.go            # 使用者管理服務
│   │   ├── task_service.go            # 任務與群組服務
│   │   └── task_execution_log_service.go # 任務執行紀錄服務
│   ├── scheduler/          # cron 排程器，執行 http/rpc 任務、記錄執行結果、清除過期紀錄
│   │   ├── cron.go              # cron.Recover 防護、每分鐘 poller、只能連允許目標的 resty client
│   │   └── jobs.go
│   ├── notify/             # Telegram 通知（任務失敗/恢復、安全事件）
│   ├── ssrf/               # 任務只能連到「允許目標」清單（ssrf.go，見下方「安全性」）
│   ├── middleware/         # 中介軟體
│   │   ├── auth_middleware.go  # session 登入、管理員、跨站請求（CSRF）防護
│   │   ├── ip_allowlist.go     # 來源 IP 白名單
│   │   └── tracing_middleware.go # trace_id（沿用 X-Request-ID 或自動產生）
│   └── router/             # 路由設定，同時負責服務 web/dist 前端靜態檔（SPA fallback）
│       └── router.go
├── pkg/                    # 公用元件（工具、輔助功能等）
│   ├── logger/             # 日誌記錄（stdout 彩色 / 檔案 JSON 分流，見下方「日誌與追蹤」）
│   ├── response/           # API 回應封裝
│   └── utils/              # 驗證器（validator.go）等公用工具
├── web/                    # Vue3 + TypeScript + Vite + Element Plus 前端（見下方「前端」）
├── .dockerignore
├── .env                    # 環境變數配置（本機，不進版控）
├── .env.example            # 環境變數範本（cp 成 .env）
├── Dockerfile              # 多階段建置映像
├── go.mod                  # Go modules 配置
├── main.go                 # 服務進入點
└── README.md               # 專案說明文件

```

## 快速開始

1. **設定環境變數**

   ```bash
   cp .env.example .env
   ```

   預設值已對應下一步 docker-compose 起的 postgres（`schedule_go` / `postgres` / `postgres` / 5432），本機開發可直接使用不需修改。

2. **啟動資料庫**

   ```bash
   cd docker
   docker compose up -d
   ```

   會啟動 `postgres:16`（5432，資料存放於 `docker/postgres/data`）。要停止則執行 `docker compose down`。

3. **執行資料庫遷移**

   回到 repo 根目錄執行（`migrate.go` 讀取的是根目錄的 `.env`，必須在此路徑下跑）：

   ```bash
   go run cmd/migrate/migrate.go
   ```

   會自動建立/更新 `User`、`Session`、`UserTOTP`、`RecoveryCode`、`UserInvite`、`Passkey`、`AllowedTarget`、`Task`、`TaskGroup`、`TaskExecutionLog` 等表，schema 有異動時重跑即可。**每次更新版本都要先跑遷移再啟動**：缺表時伺服器會直接啟動失敗（例如 `relation "allowed_targets" does not exist`）。

   **這一版的變更**：`task_execution_logs` 新增 `run_id` 欄位（一次觸發含重試共用，舊資料為空字串）並調整索引（新增 `(task_id, started_at)`、`batch_id` 改為 partial、刪除被取代的舊索引）。遷移是冪等的，重跑安全；但**資料量大時建索引（非 `CONCURRENTLY`）會鎖住該表寫入，請在離峰時段跑 migrate**，且必須先 migrate 再啟動新版（否則寫入執行紀錄會因缺 `run_id` 欄位失敗）。遷移也會新增 nullable 的 `duration_ms` 欄位（同樣需要先 migrate 再啟動），並把任務與群組舊資料的 `created_by`/`updated_by` 從使用者 id 改成使用者名稱。

   **建立第一個管理員**（系統沒有公開註冊，帳號只能由管理員或這個工具建立）：

   ```bash
   go run ./cmd/admin create --admin alice   # 會要求輸入兩次密碼（10-72 字）
   ```

   第一次登入時會被要求綁定兩步驟驗證（所有帳號強制）：用手機的驗證器 App（Google Authenticator、Microsoft Authenticator、1Password 等）掃描 QR code，並保存 10 組備用碼。

   登入後先到「**設定 → 允許目標**」加上任務要打的網域或 IP（例如 `api.example.com`、`10.0.5.0/24`，要打本機就加 `127.0.0.1`）。**清單是空的時候，所有任務都會被擋下**。其他人由管理員到「**設定 → 使用者**」產生邀請連結加入。

4. **啟動後端**

   ```bash
   go run main.go
   ```

   監聽 `.env` 的 `SERVER_PORT`（必填，`.env.example` 為 `8080`）。啟動後 cron 排程器會每分鐘掃描 `status = enabled` 的任務並執行。

5. **啟動前端**

   參考下方「前端」段落，`cd web && npm install && npm run dev`，開發伺服器預設在 http://localhost:5173。

6. **執行測試**（選用）

   ```bash
   go test ./...
   ```

   涵蓋排程（cron 註冊、HTTP 成功/重試判定、立即執行、取消）、允許目標與連線檢查、登入/2FA/passkey、headers 遮罩、IP 白名單、通知（錯誤訊息不洩漏 token）、路由權限與驗證器。排程相關程式碼可另外跑 `go test -race ./internal/scheduler/...` 檢查併發安全。

## Docker 部署

repo 根目錄的 `Dockerfile` 為多階段建置（前端 `npm run build` → Go 編譯 `server`、`migrate`、`admin` → `alpine` 執行映像，非 root 使用者）。設定一律走環境變數，映像內不含 `.env`：

```bash
docker build -t schedule-go .
docker run --rm --env-file .env schedule-go ./migrate   # 遷移（每次更新版本都要先跑）
docker run --rm -it --env-file .env schedule-go ./admin create --admin alice   # 建第一個管理員（-it 才能輸入密碼）
docker run -d --name schedule-go -p 8080:8080 --stop-timeout 30 --restart unless-stopped \
  -v $(pwd)/logs:/app/logs --env-file .env schedule-go   # 啟動
```

其他伺服器端指令（直接連 DB，不受登入與 IP 白名單影響，被鎖在外面時用）：

```bash
docker run --rm --env-file .env schedule-go ./admin invite [--admin] bob   # 產生邀請連結（印出 /invite#token=…，前面接網站網址）
docker run --rm --env-file .env schedule-go ./admin reset-mfa bob          # 手機掉了：清掉 2FA、備用碼、passkey 與所有登入
```

**更新版本**：`docker build` → `./migrate` → 停掉舊容器 → 用同樣參數啟動新容器。

**上線後第一件事**：用管理員登入、綁 2FA，到「允許目標」加上任務要連的目標（清單空的時候所有任務都會被擋）。

部署前請調整 `.env`（`.env.example` 是本機開發值，不宜直接沿用）：

- `APP_SECRET` 換成至少 32 字元的隨機字串（`openssl rand -base64 32`），不要保留 `change-me-…`。它用來加密兩步驟驗證的金鑰：**換掉它，所有人的 2FA 都要重新綁定**（用 `./admin reset-mfa <name>` 逐一重設）。
- 伺服器時間要準（開 NTP），差太多驗證碼會一直錯。
- `COOKIE_SECURE`：有 HTTPS 時設 `true`（預設值）；純 http 的測試機要設 `false`，否則瀏覽器不會送出登入 cookie，會一直被導回登入頁。
- 前面有反向代理（Caddy、nginx）時，把代理的 IP 填進 `TRUSTED_PROXIES`，否則伺服器看到的來源 IP 全都是代理的 IP（影響 IP 白名單與登入鎖定）。
- `APP_ENV=production`。`.env.example` 為 `development`，會讓 gin 維持 debug 模式並把 `LOG_LEVEL` 預設成 `debug`。
- `POSTGRES_HOST` 要改成容器可達的位址：Docker Desktop 用 `host.docker.internal`；Linux 需加上 `--add-host=host.docker.internal:host-gateway`，不能用 `127.0.0.1`。
- 要保留 `logs/app.log` 時掛載 volume：`-v $(pwd)/logs:/app/logs`（目錄需讓 uid `10001` 可寫，例如 `mkdir logs && sudo chown 10001 logs`），否則容器重建後日誌會消失。
- 只給公司網路用時，設 `ALLOWED_CLIENT_IPS`（例如 `10.0.0.0/8`）。設錯被擋在外面時，頁面會顯示伺服器看到的 IP；改 `.env` 後重啟容器即可。
- 要用 passkey 時設 `WEBAUTHN_RP_ID` / `WEBAUTHN_ORIGINS`（需要 HTTPS 網域，或用 `localhost` 測試）。純 http + IP 的測試機不用設。

映像內建 `HEALTHCHECK`，打 `GET /healthz`。

關機時會先中止並等待進行中的排程與立即執行批次（兩段各最長 10 秒），再關閉 HTTP 服務（最長 10 秒），最壞約 30 秒，總計可能超過 Docker 預設 10 秒的 stop 寬限：`docker run` 需加 `--stop-timeout 30`（compose 用 `stop_grace_period: 30s`）。

## VM 部署（不用 Docker）

在本機編譯，只把成品傳到 Linux VM，用 systemd 跑。VM 不需要裝 Go、Node 或 Docker。第一次與之後更新都是同一個指令：

```bash
./deploy.sh user@vm          # VM 是 x86
./deploy.sh user@vm arm64    # VM 是 arm
```

**執行前**：

- 你的電腦（執行 `deploy.sh` 的那台）要有 Go（版本見 `go.mod`）、Node.js 22 以上（含 npm）、`rsync`、`ssh`，因為程式是在這裡編好才傳過去。
- VM 的 systemd 要 250 以上（Ubuntu 24.04+、Debian 12+、RHEL 9+；Ubuntu 22.04 是 249，不能用；用 `systemctl --version` 看），要有 `rsync`、`curl`。
- ssh 使用者要有 sudo 權限。
- VM 上要先有 `/opt/schedule-go/.env`（腳本不會傳它；設定值參考上面「部署前請調整 `.env`」，`POSTGRES_HOST` 直接填 VM 連得到的位址）。**密碼不要放進去**，有 `APP_SECRET`、`POSTGRES_PASSWORD`、`TELEGRAM_BOT_TOKEN`、`AUDIT_POSTGRES_PASSWORD`、`AUDIT_TELEGRAM_BOT_TOKEN` 的值部署會停下來。

最少要有：

```
APP_ENV=production
SERVER_PORT=8080
POSTGRES_HOST=
POSTGRES_PORT=5432
POSTGRES_USER=
POSTGRES_DATABASE=
TELEGRAM_CHAT_ID=
```

沒有 HTTPS（用 `http://` 連）要再加 `COOKIE_SECURE=false`，不然會登入不了。

**第一次部署會請你輸入密碼**（畫面不顯示）：

| 名稱 | 可以留空嗎 |
|---|---|
| `POSTGRES_PASSWORD` | 不行 |
| `APP_SECRET` | 按 Enter 自動產生。**產生後用 `sudo schedule-go-secrets show APP_SECRET` 抄一份到密碼 app**，弄丟的話所有人的 2FA 都要重綁。DB 已經有人在用時要貼舊的那個 |
| `TELEGRAM_BOT_TOKEN` | 可以，但不會有任何通知；要和 `.env` 的 `TELEGRAM_CHAT_ID` 一起填或一起空，只填一半部署會停、服務不啟動 |

密碼用 `systemd-creds` 加密存在 `/etc/schedule-go/secrets/`，服務啟動時 systemd 才解密給它。加密金鑰在同一台主機（`/var/lib/systemd/credential.secret`，只有 root 能讀），所以擋得住一般帳號、單獨外流的設定檔，**擋不住 root 或整顆硬碟被拿走**。換一台 VM 時這些檔案搬過去也解不開，要重新輸入，`APP_SECRET` 貼原本那個。

```bash
sudo schedule-go-secrets list                    # 哪些設定了（不顯示內容）
sudo schedule-go-secrets set POSTGRES_PASSWORD   # 換密碼，之後 sudo systemctl restart schedule-go
sudo schedule-go-secrets rm TELEGRAM_BOT_TOKEN   # 刪除
```

**權限**：服務用專用帳號 `schedule-go` 執行（不能登入、不能 sudo）。程式與 `.env` 歸 root，服務只能寫 `logs/`。

**腳本做的事**（`deploy.sh` 在本機、`deploy/remote.sh` 在 VM）：編前端與 `server`/`migrate`/`admin`/`audit` → rsync 到 VM → 檢查 systemd 版本、`.env` 與密碼（有問題就停，不動正在跑的版本）→ 安裝到 `/opt/schedule-go`（舊的 `server` 備份為 `server.prev`）→ 安裝 systemd 與 journal 設定（`deploy/`）→ 跑 `./migrate` → 重啟 → 等 `/healthz` 通過。migrate 失敗會中止，舊版繼續跑；沒有自動回滾，要回滾就把 `server.prev` 換回 `server` 再 `systemctl restart schedule-go`。

**第一次上線**建管理員：`sudo schedule-go-run admin create --admin alice`。VM 上的 `admin`、`migrate` 都要用 `sudo schedule-go-run` 執行，直接跑會讀不到密碼。接著照上面的「上線後第一件事」到「允許目標」加目標。

其他指令（本文件其他地方寫的 `./admin …`，在 VM 上都這樣打）：

```bash
sudo schedule-go-run admin invite [--admin] bob   # 產生邀請連結
sudo schedule-go-run admin reset-mfa bob          # 手機掉了：清掉 2FA、備用碼、passkey 與所有登入
```

**Log**：
- `logs/app.log` 程式自己輪替（每檔 10MB、留 5 份、10 天）。
- stdout 進獨立的 journal namespace，只保留 14 天、500MB，不影響 VM 上其他服務（`deploy/journald@schedule-go.conf`，需 systemd 245+）。看 log 要加 namespace：

```bash
journalctl --namespace=schedule-go -u schedule-go -f
systemctl status schedule-go
curl localhost:8080/healthz
```

**開關**：

```bash
sudo systemctl restart schedule-go          # 重啟
sudo systemctl stop schedule-go             # 停止，重開機後會再啟動
sudo systemctl disable --now schedule-go    # 停止，重開機也不啟動（再跑一次 deploy.sh 會重新打開）
```

### 每日比對

每天早上 9 點（台北時間）比對 7 張表：`users`、`passkeys`、`user_totps`、`recovery_codes`、`allowed_targets`、`tasks`、`task_groups`，跟上次的快照不同就發 Telegram。**沒變也會發，哪天沒收到就是有問題。** 它是獨立的小程式，由 systemd timer 用 root 執行、跑完就結束，服務被駭也關不掉它。

設定（第一次部署完、表都建好之後做）：

> 從沒有 `task_groups` 比對的舊版升級：用 DB 管理員執行一次 `GRANT SELECT ON task_groups TO schedule_go_audit;`，否則比對會失敗。

1. 建唯讀 DB 帳號。在有這個 repo、連得到 DB 的電腦上（檔案不會留在 VM），用 DB 管理員執行 `psql -h <DB主機> -U postgres -d <資料庫> -f deploy/audit-role.sql`，再進 `psql` 打 `\password schedule_go_audit` 設密碼。
2. VM 的 `/opt/schedule-go/.env` 加上 `AUDIT_POSTGRES_USER=schedule_go_audit`。
3. `sudo schedule-go-secrets init-audit`：輸入 DB 密碼；bot token 按 Enter 就共用主服務的 bot 與聊天室（送到安全通知的 topic）。
4. 再跑一次 `./deploy.sh`，它會啟用排程。DB 帳號與密碼只設一個，或完全沒有 Telegram 時，部署會停。
5. `sudo systemctl start schedule-go-audit` 馬上跑一次，建立基準。確認訊息裡的管理員名單正確。

**共用 bot 的缺點**：直接改 DB 照樣抓得到；但如果是**服務本身**被駭，對方拿得到這隻 bot，能假冒「沒有變動」，也能刪掉真的警告。要擋這個，就另開一隻 bot 和另一個聊天室：`sudo schedule-go-secrets set AUDIT_TELEGRAM_BOT_TOKEN`，並在 `.env` 加 `AUDIT_TELEGRAM_CHAT_ID=…`。

```bash
systemctl list-timers schedule-go-audit.timer                      # 下次什麼時候跑
journalctl --namespace=schedule-go -u schedule-go-audit -n 50      # 完整變動清單（Telegram 放不下時看這裡）
sudo systemctl disable --now schedule-go-audit.timer               # 關掉（再部署會重新打開）
```

- 平常 `systemctl status schedule-go-audit` 顯示 `inactive` 是正常的。
- 收到變動時，跟平常的「安全通知」對：那邊沒有的就要問清楚是誰做的。正常但不會有安全通知的操作：停用／啟用或刪除帳號、取消管理員權限、刪除 passkey、第一次綁定 2FA、用 `admin` 指令做的事。其餘的就是有人直接改 DB。
- 快照在 `/var/lib/schedule-go-audit/snapshot.json`，只有 root 能讀。帳號名稱、狀態、排程這類欄位存原值，其餘（密碼、headers、endpoint、payload 等）只存 SHA-256。
- 平常就會自己變的欄位不比（登入時間、連續失敗次數、`updated_at`、passkey 計數器等）。升級版本新增欄位時會通知一行「多了欄位」。
- 發送成功才換新快照。送不出去或 DB 連不上時每 5 分鐘重試，最多跑 3 次。

只有 VM 部署有每日比對，Docker 部署沒有。

**擋不住的**：root 被拿走；服務被駭後密碼被讀走；直接塞假的 `sessions`；在兩次比對之間改了又改回去。

## 環境變數 (.env)

| 變數 | 說明 | 預設 |
|---|---|---|
| `APP_ENV` | 應用程式環境（`development`/`production` 等）。非 `development` 時 gin 用 release 模式、stdout log 改 JSON、預設 `LOG_LEVEL` 為 `info` | `development` |
| `SERVER_PORT` | Gin 監聽埠（必填） | - |
| `APP_SECRET` | 應用程式金鑰（必填，至少 32 字元；VM 部署放 `schedule-go-secrets`，不放 `.env`），用來加密 2FA 金鑰；太短或缺少會在啟動時 `log.Fatalf`。更換後所有人的 2FA 失效 | - |
| `SESSION_MAX_AGE` | 登入 session 最長有效秒數，到期要重新登入 | `604800`（7 天） |
| `COOKIE_SECURE` | session cookie 是否只走 HTTPS。純 http 環境要設 `false` | `true` |
| `ALLOWED_CLIENT_IPS` | 允許連進來的來源 IP / CIDR（逗號分隔）；網頁與 API 都擋，`/healthz` 不擋。留空 = 不限制。格式錯誤會啟動失敗。被擋時頁面會顯示伺服器看到的 IP | 空 |
| `WEBAUTHN_RP_ID` / `WEBAUTHN_ORIGINS` | Passkey 設定：網域（如 `scheduler.example.com`）與瀏覽器來源（如 `https://scheduler.example.com`，逗號分隔多個）。兩個都空 = 不提供 passkey；只設一個啟動失敗。瀏覽器只在 https 或 localhost 允許 passkey。RP ID 設定後不要改，改了已註冊的 passkey 全部失效。**本機測試**：`WEBAUTHN_RP_ID=localhost`、`WEBAUTHN_ORIGINS=http://localhost:8080,http://localhost:5173`（後端與 Vite dev server 兩個來源） | 空 |
| `TRUSTED_PROXIES` | 信任的反向代理 IP / CIDR，只有它們送來的 `X-Forwarded-For` 才採用。留空 = 一律用 TCP 連線 IP（避免 header 被偽造） | 空 |
| `EXECUTION_LOG_RETENTION_DAYS` | 任務執行紀錄保留天數，超過會被每日排程清除 | `120` |
| `TIMEZONE` | 應用時區（IANA 名稱）。cron 排程、資料庫連線 `TimeZone`、日誌時間戳（`time.Local`）都以此為準，不受主機/容器本機時區影響；無效值會在啟動時 `log.Fatalf`。單一任務可在排程前加 `CRON_TZ=` 覆寫，如 `CRON_TZ=Asia/Tokyo 0 9 * * *` | `Asia/Taipei` |
| `LOG_LEVEL` | logrus 最低輸出等級（`debug`/`info`/`warn`/`error`...） | 開發環境 `debug`，其餘 `info` |
| `POSTGRES_HOST` / `_PORT` / `_USER` / `_PASSWORD` / `_DATABASE` | PostgreSQL 連線資訊，必填；任一項缺少會在啟動時 `log.Fatalf`。`_PASSWORD` 在 VM 部署放 `schedule-go-secrets` | - |
| `POSTGRES_SSLMODE` / `_MAX_OPEN_CONNS` / `_MAX_IDLE_CONNS` / `_CONN_MAX_LIFETIME_MINUTES` | 選填 | `disable` / `25` / `5` / `60` |
| `TELEGRAM_BOT_TOKEN` / `TELEGRAM_CHAT_ID` | 唯一的通知管道（任務失敗/恢復、安全事件都送到這個 chat）；兩個都留空 = 全部通知關閉（正式環境啟動時記一行警告），只填一個啟動失敗。token 在 VM 部署放 `schedule-go-secrets` | - |
| `TELEGRAM_TASK_TOPIC_ID` / `TELEGRAM_SECURITY_TOPIC_ID` | 選填。群組開了「主題」時，任務通知、安全通知各送到哪個 topic（`message_thread_id`，topic 內訊息連結 `t.me/c/<群組>/<topic>/<訊息>` 中間的數字）；留空送到群組主畫面；不是正整數會在啟動時 `log.Fatalf` | - |
| `AUDIT_POSTGRES_USER` / `AUDIT_TELEGRAM_CHAT_ID` | 每日比對用的唯讀 DB 帳號與聊天室（只有 VM 部署用；聊天室留空 = 共用 `TELEGRAM_CHAT_ID`），見「每日比對」 | - |

## API 端點

> **除了 `POST /api/auth/login`、`POST /api/auth/logout`、`POST /api/auth/invite/{check,accept}`、passkey 登入（`/api/auth/passkey/*`）與 `/healthz`，所有端點都需要完整登入**（密碼 + 兩步驟驗證，帶 `session` cookie），否則回 401。`/api/users` 另外需要管理員權限（403）。

**錯誤回應格式**：所有回應皆為 `{code, message, data, error, trace}`。驗證失敗（400）時 `error` 為 `[{field, tag, param}]` 陣列，`field` 使用 JSON 欄位名（如 `endpoint`、`retry_count`），前端據此翻成中文欄位與錯誤訊息（`web/src/api/client.ts`）。

**健康檢查**：`GET /healthz`（在 `/api` 之外，不掛 tracing，也不寫進 gin access log）。資料庫 ping 成功回 200 `{"status":"ok"}`，失敗回 503，供容器/負載平衡器探測。

**Auth**（`/api/auth`）：
- `POST /login`：密碼正確時設定 `session` cookie（`HttpOnly`、`SameSite=Lax`，`Secure` 依 `COOKIE_SECURE`），回傳使用者資料與 `mfa_state`：`need_mfa`（已綁定，接著呼叫 `/mfa/verify`）或 `need_enroll`（還沒綁定，接著走 `/mfa/enroll/*`）。這兩種狀態的 session 只能呼叫下面標「半登入可用」的端點。cookie 只含隨機 token，DB 只存它的 SHA-256。停用的帳號回 401。
- **鎖定**：同一個「帳號 + 來源 IP」的密碼錯誤與驗證碼錯誤合計 5 次，鎖 15 分鐘（回 429）；兩步驟驗證通過才清零，所以知道密碼也不能靠重新登入換新的猜測次數。別人亂試鎖不到你的 IP。
- `POST /logout`：刪除這個 session（伺服器端立即失效）。
- `GET /me`（半登入可用）：目前使用者（含 `is_admin`、`mfa_state`；完整登入時另帶 `recovery_codes_left`）。
- `POST /mfa/verify`（半登入可用）：body `{code}`，6 位數驗證碼或備用碼（`xxxxx-xxxxx`，不分大小寫）。成功後換一個新的完整登入 session。同一組驗證碼不能用兩次，備用碼用過即作廢。
- `POST /mfa/enroll/start`（半登入可用）：產生新的 TOTP 金鑰，回 `{secret, otpauth_url, qr_code}`（`qr_code` 是 PNG data URL）。第一次綁定不需 body；已登入的人換手機重新綁定要帶 `{password, code}`。
- `POST /mfa/enroll/confirm`（半登入可用）：body `{code}` 確認綁定，回 `{recovery_codes}`（10 組，只顯示一次，舊的作廢）。第一次綁定成功即換成完整登入；綁定（含換手機）成功後，這個帳號其他裝置的登入全部作廢。帳號已綁定時，「第一次綁定」的半登入 session 不能再用（回 409）。
- `POST /mfa/recovery-codes`：重新產生備用碼，body `{password, code}`。
- `PUT /password`：改自己的密碼，body `{old_password, new_password}`；成功後其他裝置全部登出。
- 沒有公開註冊：帳號由管理員邀請（建議）或在 `/api/users` 直接建立，第一個管理員用 `./admin create --admin <name>`。
- 邀請：管理員只決定帳號名稱與角色，產生 `<網站>/invite#token=…` 連結（token 在 `#` 後面，瀏覽器不會送給伺服器，不會進 log；DB 只存 SHA-256）。24 小時內有效、只能用一次；同一個名稱重新邀請，舊連結就失效。對方開連結 → `POST /api/auth/invite/check {token}`（回帳號名稱）→ 設密碼 `POST /api/auth/invite/accept {token, password}` → 直接登入成「要綁 2FA」的狀態。伺服器上也可用 `./admin invite [--admin] <name>`（印出 `/invite#token=…`，前面接上網站網址）。

**User**（`/api/users`，僅管理員）：
- `GET /`（清單，可用 `name`（模糊比對）/`limit`/`offset`）、`GET /:id`、`POST /`、`PUT /:id`（`password` 留空代表不更改密碼；前端的「重設密碼」按鈕就是帶新密碼呼叫它）、`DELETE /:id`
- `PATCH /:id/status`（body 僅需 `{"status": "enabled"|"disabled"}`，只切換啟用狀態）
- `POST /invites`（body `{user_name, is_admin}`）：建立邀請，回 `{token, user_name, expires_at}`。名稱已存在回 409。
- `GET /invites`：列出未過期的邀請（`id` 就是帳號名稱，不回 token）；`DELETE /invites/:id`：以帳號名稱撤銷邀請。
- `POST /:id/reset-mfa`：清掉該使用者的兩步驟驗證、備用碼與所有 session，下次登入要重新綁定（手機遺失時用）。不能重設自己的。也可在伺服器上用 `./admin reset-mfa <name>`。
- 密碼 10-72 字，bcrypt 雜湊儲存。停用、刪除或改密碼時，該使用者所有 session 立即失效。
- 不能停用/刪除自己，也不能在這裡改自己的密碼（走 `PUT /api/auth/password`）；任何讓系統沒有啟用中管理員的操作回 409。

**Task**（`/api/tasks`）：
- `GET /`（清單，可用 `status`/`group_id`（`none` = 未分組）/`type`（`http`/`rpc`）/`name`（模糊比對）/`sort_field`/`sort_order`/`limit`/`offset`）；每筆多帶 `next_run_at`（unix 秒，只有已啟用且已排程的任務有值，否則 `null`）、`recent_results`（最近 10 次排程觸發的最終結果 `success`/`failed`，由舊到新，沒有紀錄為 `[]`）、`target_allowed`（不查 DNS 的快速判斷，`false` = 確定不在允許清單）
- `GET /:id`、`POST /`、`PUT /:id`（整包更新，`name`/`schedule`/`type`/`endpoint` 皆為必填）、`DELETE /:id`
- `PATCH /:id/status`（body 僅需 `{"status": "enabled"|"disabled"}`，只切換啟用狀態）
- `POST /cron/preview`（body `{schedule}`，回 `{next: [...]}` 未來 5 次執行時間；表達式錯誤回 400；任務表單的排程預覽用）
- `POST /:id/run`（立即執行，不受排程狀態影響；非同步，立刻回傳 `batch_id`）。body 可選 `{"repeat": 1-1000, "interval_ms": 100-60000}`，預設執行 1 次（每批可重複 1 到 1000 次）；同一任務同時只允許一批（重複觸發回 409），全站同時最多 10 批（超過回 429）。`GET /runs/active` 列出全站進行中的立即執行批次（任何登入者可看，`/executions` 頁頂端也會顯示）；立即執行不會與排程互斥，排程時間到會同時執行。中途某次失敗不會中斷剩下的次數；手動觸發不計入連續失敗門檻，不會誤發通知。
- `GET /:id/run/:batch_id`（查詢立即執行批次進度：回 `{batch_id, running, logs}`；`running` 為 `false` 時 `logs` 保證已完整；不存在的 batch_id 回 `running=false`、`logs=[]`）
- `DELETE /:id/run`（取消該任務進行中的批次，立刻中斷正在進行的呼叫與剩餘重試；中斷的那筆記為失敗、錯誤訊息帶 `context canceled`；沒有進行中的批次回 404）
- `GET /:id/stats`（近 30 天成功率 `success_rate_30d`、平均耗時 `avg_duration_ms_30d`（沒有毫秒耗時資料時為 `null`）、最近 10 次失敗數 `recent_fail_count`；只採計排程觸發的最終結果，即時 SQL 聚合）
- `created_by`/`updated_by` 由伺服器依登入者填使用者名稱（請求帶的 `user_id` 會被忽略）。使用者名稱是登入帳號，建立後不能改（`PUT /api/users/:id` 帶的 `user_name` 會被忽略）。任務名稱最多 100 字、群組名稱最多 50 字。HTTP 任務的回應本文超過 10 MiB 記為失敗且不重試。
- 建立/更新時 `type` 限定 `http`/`rpc`、`schedule` 必須是合法的標準 cron 表達式，兩者驗證失敗會在寫入資料庫前被擋下（回 400），不會留下無法排程的孤兒資料。
- 任務新增以下欄位（皆選填，有預設值）：
  - `retry_count`（0-5，失敗時額外重試次數）、`retry_delay_ms`（0-30000，每次重試間隔毫秒，固定值不做指數退避）
  - `timeout_seconds`（1-120，單次 HTTP/RPC 呼叫逾時秒數，預設 10）
  - `headers`（自由 JSON 字串，如 `{"Authorization":"Bearer xxx"}`；http 任務轉成 request headers、rpc 任務轉成 gRPC metadata；DB 明文儲存。**API 回應裡的值一律遮成 `******`**（key 保留，執行紀錄帶出的任務也一樣）；修改時送回 `******` 代表沿用舊值（目標的類型、協定、主機或埠號有改時不能沿用，回 400），新建任務或新的 key 用 `******` 回 400。目標把 header 值原樣回傳時，執行紀錄與失敗通知裡會換成 `[已遮住:<header 名稱>]`，無法還原；少於 8 字元的值與 `Content-Type` 等一般 header 不遮，被編碼過的值抓不到）
  - `success_status_codes`（僅 http 任務；逗號分隔的狀態碼或類別，如 `200,201,2xx`，最多 100 字元。留空沿用預設：HTTP 400 以下視為成功。有設定時，符合者即成功（可把 `404` 之類設為成功）；不符合者失敗，其中 5xx 仍可重試、其餘不重試）
  - `notify_fail_threshold`（1-20，連續失敗達此次數發一次 Telegram 失敗通知，之後靜音，成功時再發一次恢復通知；0 表示不通知）

**TaskGroup**（`/api/tasks/group`）：`GET /`（可用 `status`/`name`/`sort_field`/`sort_order`/`limit`/`offset`；每筆多帶 `task_count`，含所有狀態的任務數）、`GET /:id`、`POST /`、`PUT /:id`、`DELETE /:id`。群組 `PUT` 成 `disabled` 或 `DELETE`，都會把底下仍為 `enabled` 的任務改成 `disabled` 並取消排程（`DELETE` 回應帶 `deactivated_tasks: [{id, name}]`）；改回 `enabled` 不會自動恢復子任務。刪除群組不會刪任務，只會讓它們的 `group_id` 變 `null`。

**執行紀錄**（`/api/tasks/logs`）：`GET /`（可用 `task_id`/`task_name`/`group_id`/`source`（`cron`/`manual`）/`run_id`/`final_only=true`（只看每次觸發的最終結果）篩選，`limit`/`offset` 分頁，每筆帶 `task.name`/`task.group.name`）、`GET /:id`。刪除任務會連動刪除其紀錄。每筆紀錄的欄位：
- `source`（`cron`/`manual`，區分是排程自動觸發還是立即執行手動觸發）
- `batch_id`（立即執行的批次 id；排程觸發為空字串）、`run_id`（一次觸發含所有重試共用的 id，cron 與立即執行都有；升級前的舊資料為空字串）
- `duration_ms`（該次嘗試耗時毫秒；升級前的舊資料為 `null`）
- `attempt_number`（第幾次嘗試，從 1 開始）、`is_final_attempt`（是否為該次觸發（含重試）的最後一筆；有設重試的任務每次嘗試各存一筆，只有最後一筆為 `true`）

**失敗重試與通知**：網路錯誤/逾時/HTTP 5xx 依 `retry_count`/`retry_delay_ms` 重試，HTTP 4xx 與格式錯誤不重試。只有排程觸發的最終結果會累計連續失敗次數（失敗 +1、成功清零）；剛好等於 `notify_fail_threshold` 時發一次 Telegram 失敗通知，之後靜音，恢復成功時再發一則恢復通知。通知失敗只記 log，不影響任務。

**儀表板**（`/api/dashboard`）：`GET /stats`，全站統計——啟用/停用任務數、近 24 小時執行次數與成功率、失敗次數 Top 5、目前連續失敗中的任務；口徑同 `/tasks/:id/stats`，即時聚合不做快取。

**允許目標**（`/api/allowed-targets`）：`GET /` 回 `{targets, blocked_tasks}`（所有登入者可看；每筆規則帶 `task_count`＝被它涵蓋的任務數，`blocked_tasks` 是目前被擋的任務）、`POST /check`（body `{type, endpoint}`，回 `{allowed, error}`，任務表單即時檢查用，所有登入者可用）、`POST /`（管理員，body `{pattern, note}`；格式錯誤 400、重複 409）、`DELETE /:id`（管理員）。規則見下方「安全性」。

**通知**（`/api/notify`）：`GET /config` 回傳 `{telegram_configured}`（只看有沒有設定，不回傳 token），任務表單用它提醒「設了門檻但 Telegram 沒設定」；`POST /test`（管理員）同步送測試訊息到任務、安全兩個 topic（相同只送一次），失敗回 502 和原因。

**安全通知**（送到同一個 Telegram chat，都附 IP）：帳號 + IP 連續輸錯被鎖定、用備用碼通過 2FA、重新綁定 2FA、重新產生備用碼、新增 passkey、改自己的密碼、管理員建立帳號／給管理員權限／重設別人的密碼／重設別人的 2FA、透過邀請建立帳號、建立／修改／啟用停用／刪除任務、把群組存成停用或刪除群組、新增／刪除允許目標。任務通知只寫名稱與目標主機，不寫完整網址（可能帶 token）。每次成功登入、登出、停用/刪除帳號、刪除 passkey 不通知（不會提高風險，或太吵）。`./admin` CLI 的操作不通知（有伺服器權限的人本來就能做任何事），但 VM 上的「每日比對」會列出來。

## 安全性

- **允許目標清單**：`http`/`rpc` 任務只能連到管理員在「設定 → 允許目標」列出的目標，**清單為空時所有任務都會被擋**。格式：`api.example.com`（只含該網域）、`*.example.com`（所有子網域，不含 example.com 本身）比對網址上的主機名稱；`10.0.5.0/24`、`10.0.5.3` 比對實際連到的 IP。雲端 metadata（`169.254.0.0/16`、`fd00:ec2::254`、`100.100.100.200`）、link-local、multicast、`0.0.0.0` **永遠禁止**；本機（`127.0.0.1`）只有清單用 IP 明寫才放行，網域解析到本機一律擋。檢查在實際連線當下對解析後的 IP 進行（不受 DNS rebinding 影響），轉址也會再檢查；移出清單立即生效。建立/修改任務時也會先檢查，不在清單上回 400。
- **Passkey**：設定 `WEBAUTHN_*` 後，使用者可在「設定 → 帳號」新增 passkey（要先輸入密碼 + 驗證碼），之後登入頁按「用 passkey 登入」即可，不用輸入帳號、密碼與驗證碼（passkey 要求解鎖裝置，所以算完整登入）。管理員重設某人的 2FA 時，他的 passkey 也一起刪除。API：`GET /api/auth/passkey/enabled`、`POST /api/auth/passkey/login/{begin,finish}`（不需登入），`GET /api/auth/passkeys`、`POST /api/auth/passkeys/register/{begin,finish}`、`DELETE /api/auth/passkeys/:id`（需登入）。
- **登入**：伺服器端 session（登出、停用帳號立即生效），所有帳號強制 TOTP 兩步驟驗證（金鑰以 AES-GCM 加密，備用碼只存 SHA-256），改資料的請求用 `http.CrossOriginProtection` 擋跨站請求。
- **來源 IP 白名單**：`ALLOWED_CLIENT_IPS`（見環境變數）。被鎖在外面時，清空該變數或加上正確 IP 後重啟即可；`./admin` 直接連資料庫，不受白名單影響。

## 日誌與追蹤

- `logs/app.log`（`lumberjack` 輪替：10MB/份、保留 5 份、10 天、壓縮）以 **JSON** 格式寫入，可直接用 `jq` 過濾，例如：`jq 'select(.trace_id=="xxxxx")' logs/app.log`。
- 終端機（stdout）輸出彩色、人類可讀的格式，兩者格式不同但內容一致（含 `trace_id`、錯誤內容等欄位）。
- 每個 API 請求都會被指派一個 `trace_id`：若請求帶有 `X-Request-ID` header 就沿用，否則自動產生；同一個值會出現在 API 回應的 `trace` 欄位、回應的 `X-Request-ID` header，以及該請求相關的所有 log 行中，方便串接排查。
- 輸出等級由 `LOG_LEVEL` 環境變數控制（見上方環境變數表）。
- 5xx 錯誤後端不回傳內部錯誤細節（只寫進日誌），前端的錯誤提示會附上 `（trace: xxx）`，回報問題時提供此值即可用上面的 `jq` 指令查到對應日誌。

## 前端

```bash
cd web
npm install
npm run dev      # 開發伺服器，透過 vite.config.ts 的 proxy 打後端 /api（後端埠設定於 web/.env.development 的 VITE_BACKEND_PORT）
npm run build    # 產出 web/dist，供 Go 後端同源服務（含 vue-tsc 型別檢查）
```

正式部署只要 `npm run build`，Go 執行檔會直接服務 `web/dist/` 並提供 SPA fallback，不需要 nginx，也不需要 CORS。

**頁面**（左側導覽 4 項）：

| 導覽 | 路徑 | 說明 |
|---|---|---|
| 總覽 | `/dashboard` | 全站儀表板（首頁） |
| 任務 | `/tasks` | 清單，左側是群組篩選（群組的新增/編輯/刪除也在這裡）；勾選後可「刪除所選」（限目前這頁）；篩選條件會同步到網址。新增/編輯是整頁表單 `/tasks/new`、`/tasks/:id/edit`（即時檢查 endpoint 是否在允許清單、預覽未來 5 次執行時間）。詳情 `/tasks/:id`（概覽）與 `/tasks/:id/logs`（該任務的執行紀錄） |
| 執行紀錄 | `/executions` | 預設只看每次觸發的最終結果，展開可看全部重試嘗試，點開看完整輸出 |
| 設定 | `/settings/…` | `users` 使用者與邀請（管理員）、`targets` 允許目標、`notify` 通知、`account` 帳號（改密碼、備用碼、換手機、passkey） |

使用者列表每列有獨立的「重設密碼」按鈕（編輯對話框不含密碼欄）。舊路徑（`/groups`、`/users`、`/allowed-targets`、`/account`）會自動導向新位置。

「立即執行」開啟側邊抽屜，換頁後仍會持續輪詢進度，左側導覽會顯示「N 批執行中」。可在導覽列切換淺色/深色主題（記在瀏覽器 `localStorage`）。清單與詳情頁會自動背景刷新（任務清單 120 秒、其餘 30 秒，不蓋 loading），導覽列的開關可關閉，全站共用。
