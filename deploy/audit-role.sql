-- 每日比對用的唯讀 DB 帳號。第一次部署（表都建好）之後，用 DB 管理員執行一次：
--   psql -h <DB主機> -U postgres -d <資料庫> -f audit-role.sql
-- 接著設密碼（會請你輸入，不會留在紀錄裡）：在 psql 打  \password schedule_go_audit
CREATE ROLE schedule_go_audit LOGIN;
ALTER ROLE schedule_go_audit SET default_transaction_read_only = on;
GRANT USAGE ON SCHEMA public TO schedule_go_audit;
GRANT SELECT ON users, passkeys, user_totps, recovery_codes, allowed_targets, tasks, task_groups, user_invites TO schedule_go_audit;
