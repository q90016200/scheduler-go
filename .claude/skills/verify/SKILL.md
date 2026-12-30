---
name: verify
description: 在丟棄式環境跑起 schedule-go 並用瀏覽器實際操作驗證
---

- 別用 repo 的 `.env`/DB：`git archive HEAD | tar x -C <暫存目錄>`（未 commit 的改動要另外複製），在那裡寫自己的 `.env`（`APP_ENV=development`、`COOKIE_SECURE=false`、Telegram 留空）。
- DB：`docker run -d --rm -e POSTGRES_PASSWORD=postgres -e POSTGRES_DB=schedule_go -p 127.0.0.1:0:5432 postgres:16`
- 建置：`web/` 下 `npm ci && npm run build`；`go build` `.`、`./cmd/{migrate,admin,audit}`。先 migrate，再 `echo '<密碼>' | ./admin create --admin boss`。
- 瀏覽器：另一個暫存目錄 `npm i playwright-core`，`chromium.launch({channel:'chrome'})`。首次登入要綁 TOTP：點「手動輸入金鑰」拿 secret 自己算碼；同一個 30 秒區間的碼不能重用。
- 打 loopback 目標要先在 設定→允許目標 加 `127.0.0.1`。gRPC 目標用自帶的 health + reflection（`grpc.health.v1.Health/Check`）。
- `./audit` 會真的打 Telegram：用假 token + `HTTPS_PROXY=http://127.0.0.1:1`、`STATE_DIRECTORY=<暫存>`。
