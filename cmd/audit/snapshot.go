package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
)

// table 一張要比對的表。預設每個欄位都比、而且只存指紋；新加的欄位自動納入，不用回來改這裡
type table struct {
	name  string
	key   string
	plain []string // 不是機密、可以存原值並顯示在通知裡的欄位
	skip  []string // 平常就會自己變的欄位，不比，否則天天誤報

	ignoreRemoved bool   // 平常就會自己消失的列，少了不報
	query         string // 不是一般的表：改用這個查詢，每列回傳一個含 key 的 JSON
}

// dbObjectsQuery 資料庫裡會自己做事的東西：函式、觸發器、rule。服務本身一個都不用，
// 被塞進來的話，換掉 DB 密碼之後還是會繼續動手腳。view 的 rule 與系統內建的不算；
// event trigger 要 superuser 才能建，不看
const dbObjectsQuery = `SELECT jsonb_build_object('id', id, 'definition', definition)::text FROM (
	SELECT 'function ' || p.oid::regprocedure::text AS id,
		CASE WHEN p.prokind = 'a' THEN 'aggregate' ELSE pg_get_functiondef(p.oid) END AS definition
	FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
	WHERE n.nspname NOT IN ('pg_catalog', 'information_schema')
	UNION ALL
	SELECT 'trigger ' || quote_ident(tgname) || ' on ' || tgrelid::regclass::text, tgenabled::text || ' ' || pg_get_triggerdef(oid)
	FROM pg_trigger WHERE NOT tgisinternal
	UNION ALL
	SELECT 'rule ' || quote_ident(r.rulename) || ' on ' || r.ev_class::regclass::text, r.ev_enabled::text || ' ' || pg_get_ruledef(r.oid)
	FROM pg_rewrite r JOIN pg_class c ON c.oid = r.ev_class
	WHERE c.relkind IN ('r', 'p') AND c.relnamespace <> 'pg_catalog'::regnamespace
) o`

var tables = []table{
	{name: "users", key: "id", plain: []string{"user_name", "is_admin", "status"}, skip: []string{"updated_at"}},
	{name: "passkeys", key: "id", plain: []string{"user_id", "name"}, skip: []string{"last_used_at"}},
	{name: "user_totps", key: "user_id", plain: []string{"user_id"}, skip: []string{"last_used_step"}},
	{name: "recovery_codes", key: "id", plain: []string{"user_id", "used_at"}},
	{name: "allowed_targets", key: "id", plain: []string{"pattern", "created_by"}},
	{name: "task_groups", key: "id", plain: []string{"name", "status", "updated_by"}, skip: []string{"updated_at"}},
	// endpoint、payload、headers 都可能帶 token，只存指紋
	{name: "tasks", key: "id", plain: []string{"name", "status", "schedule", "type", "updated_by"}, skip: []string{"updated_at", "consecutive_failures"}},
	// 塞一張不會過期的管理員邀請 = 隨時能進來的後門。用掉、過期、撤銷都會刪除，屬正常
	{name: "user_invites", key: "id", plain: []string{"user_name", "is_admin", "created_by", "expires_at"}, ignoreRemoved: true},
	{name: "db_objects", key: "id", query: dbObjectsQuery},
}

// row 欄位名 → 值；plain 欄位是 JSON 原文，其餘是 sha256 指紋
type row map[string]string

type snapshot struct {
	TakenAt int64                     `json:"taken_at"`
	Tables  map[string]map[string]row `json:"tables"` // 表 → 主鍵 → 列
}

// takeSnapshot 在同一個唯讀交易裡讀完所有表
func takeSnapshot(db *gorm.DB) (*snapshot, error) {
	s := &snapshot{TakenAt: time.Now().Unix(), Tables: map[string]map[string]row{}}
	err := db.Transaction(func(tx *gorm.DB) error {
		// 服務的 DB 帳號是表的擁有者，可以加 row level security 把某些列藏起來；關掉後被過濾會直接報錯
		if err := tx.Exec("SET LOCAL row_security = off").Error; err != nil {
			return err
		}
		// 只用內建的函式與運算子：表的擁有者可以在 public 放參數型別更相符的 to_jsonb(users)，回傳假資料騙過比對
		if err := tx.Exec("SET LOCAL search_path = pg_catalog").Error; err != nil {
			return err
		}
		for _, t := range tables {
			query := t.query
			if query == "" {
				if err := checkTable(tx, t.name); err != nil {
					return err
				}
				query = "SELECT to_jsonb(t)::text FROM public." + t.name + " t"
			}
			var raws []string
			if err := tx.Raw(query).Scan(&raws).Error; err != nil {
				return fmt.Errorf("讀取 %s 失敗: %w", t.name, err)
			}
			rows := make(map[string]row, len(raws))
			for _, raw := range raws {
				id, r, err := t.convert(raw)
				if err != nil {
					return fmt.Errorf("解析 %s 失敗: %w", t.name, err)
				}
				rows[id] = r
			}
			s.Tables[t.name] = rows
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return s, err
}

// checkTable 要是真的表（不是被換成 view），而且這個帳號只能讀
func checkTable(tx *gorm.DB, name string) error {
	var got struct {
		IsTable  bool
		CanWrite bool
	}
	err := tx.Raw(`SELECT relkind = 'r' AS is_table, has_table_privilege(oid, 'INSERT,UPDATE,DELETE,TRUNCATE') AS can_write
		FROM pg_class WHERE oid = to_regclass(?)`, "public."+name).Scan(&got).Error
	if err != nil {
		return fmt.Errorf("檢查 %s 失敗: %w", name, err)
	}
	if !got.IsTable {
		return fmt.Errorf("%s 不存在或不是一般的表", name)
	}
	if got.CanWrite {
		return fmt.Errorf("比對用的 DB 帳號可以寫入 %s，請改用只能讀的帳號（deploy/audit-role.sql）", name)
	}
	return nil
}

func (t table) convert(raw string) (string, row, error) {
	var cols map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &cols); err != nil {
		return "", nil, err
	}
	r := row{}
	for col, v := range cols {
		switch {
		case slices.Contains(t.skip, col):
		case slices.Contains(t.plain, col):
			r[col] = string(v)
		default:
			if t.name == "passkeys" && col == "credential" {
				v = stableCredential(v)
			}
			r[col] = fmt.Sprintf("sha256:%x", sha256.Sum256(v))
		}
	}
	return unquote(string(cols[t.key])), r, nil
}

// stableCredential 每次用 passkey 登入都會改寫計數器與狀態，去掉它們，其餘（含公鑰）照比。
// 解析不了就整串照比，寧可誤報
func stableCredential(v json.RawMessage) json.RawMessage {
	var text string
	var cred, auth map[string]json.RawMessage
	if json.Unmarshal(v, &text) != nil || json.Unmarshal([]byte(text), &cred) != nil ||
		json.Unmarshal(cred["authenticator"], &auth) != nil {
		return v
	}
	delete(cred, "flags")
	for _, k := range []string{"signCount", "cloneWarning", "attachment"} {
		delete(auth, k)
	}
	a, err := json.Marshal(auth)
	if err != nil {
		return v
	}
	cred["authenticator"] = a
	out, err := json.Marshal(cred) // map 的 key 會排序，輸出固定
	if err != nil {
		return v
	}
	return out
}

// report 組出 Telegram 訊息與完整變動清單。old 為 nil 表示還沒有快照
func report(old, now *snapshot) (text string, details []string) {
	var b strings.Builder
	if old == nil {
		b.WriteString("🆕 每日比對：沒有舊快照，以現在的資料當基準\n如果不是第一次執行，代表快照被刪了，要查！\n")
		writeCounts(&b, now)
		b.WriteString("\n管理員：" + strings.Join(admins(now), "、") + "\n請確認這些人都對")
		return b.String(), nil
	}

	var summary []string
	for _, t := range tables {
		lines, added, changed, removed := diffTable(t, old, now)
		if len(lines) > 0 {
			summary = append(summary, fmt.Sprintf("%s：新增 %d、修改 %d、刪除 %d", t.name, added, changed, removed))
			details = append(details, lines...)
		}
	}
	last := time.Unix(old.TakenAt, 0).Format(timeFmt)
	if len(details) == 0 {
		b.WriteString("✅ 每日比對：沒有變動\n")
		writeCounts(&b, now)
		b.WriteString("\n上次比對：" + last)
		return b.String(), nil
	}

	b.WriteString("🚨 每日比對：有變動，不是你們改的就要查\n" + strings.Join(summary, "\n") + "\n")
	// Telegram 一則最多 4096 字；上面的統計一定完整，明細放得下多少算多少
	left := 3000
	for i, line := range details {
		n := len([]rune(line)) + 3
		if n > left {
			fmt.Fprintf(&b, "\n…還有 %d 筆，看 VM 的 log", len(details)-i)
			break
		}
		left -= n
		b.WriteString("\n• " + line)
	}
	b.WriteString("\n\n上次比對：" + last)
	return b.String(), details
}

func diffTable(t table, old, now *snapshot) (lines []string, added, changed, removed int) {
	was, is := old.Tables[t.name], now.Tables[t.name]
	// 升級版本會加／刪欄位，每一列都會「變」；整張表合成一行
	wasCols, isCols := columns(was), columns(is)
	var schema []string
	if len(was) > 0 && len(is) > 0 {
		for _, c := range slices.Sorted(maps.Keys(isCols)) {
			if !wasCols[c] {
				schema = append(schema, "多了欄位 "+c)
			}
		}
		for _, c := range slices.Sorted(maps.Keys(wasCols)) {
			if !isCols[c] {
				schema = append(schema, "少了欄位 "+c)
			}
		}
	}
	if len(schema) > 0 {
		lines = append(lines, t.name+" "+strings.Join(schema, "、"))
	}

	for _, id := range slices.Sorted(maps.Keys(is)) {
		before, ok := was[id]
		if !ok {
			added++
			lines = append(lines, fmt.Sprintf("%s 新增 %s%s", t.name, label(t, id, now), describe(t, is[id])))
			continue
		}
		var cols []string
		for _, c := range slices.Sorted(maps.Keys(is[id])) {
			if !wasCols[c] || before[c] == is[id][c] {
				continue
			}
			if slices.Contains(t.plain, c) {
				cols = append(cols, fmt.Sprintf("%s %s→%s", c, short(before[c]), short(is[id][c])))
			} else {
				cols = append(cols, c)
			}
		}
		if len(cols) > 0 {
			changed++
			lines = append(lines, fmt.Sprintf("%s 修改 %s：%s", t.name, label(t, id, now), strings.Join(cols, "、")))
		}
	}
	if t.ignoreRemoved {
		return lines, added, changed, removed
	}
	for _, id := range slices.Sorted(maps.Keys(was)) {
		if _, ok := is[id]; !ok {
			removed++
			lines = append(lines, fmt.Sprintf("%s 刪除 %s", t.name, label(t, id, old)))
		}
	}
	return lines, added, changed, removed
}

func columns(rows map[string]row) map[string]bool {
	cols := map[string]bool{}
	for _, r := range rows {
		for c := range r {
			cols[c] = true
		}
	}
	return cols
}

// label 給人看的名稱：任務名、帳號名、目標；其餘的表用它屬於哪個帳號
func label(t table, id string, s *snapshot) string {
	r := s.Tables[t.name][id]
	switch t.name {
	case "users":
		return short(r["user_name"])
	case "tasks":
		return short(r["name"])
	case "allowed_targets":
		return short(r["pattern"])
	case "user_invites":
		return short(r["user_name"])
	case "db_objects":
		return short(id)
	}
	uid := unquote(r["user_id"])
	if u, ok := s.Tables["users"][uid]; ok {
		return short(u["user_name"]) + " 的"
	}
	return "帳號 id " + short(uid) + " 的"
}

// describe 新增的帳號、任務附上最該看的欄位
func describe(t table, r row) string {
	switch t.name {
	case "users":
		return fmt.Sprintf("（is_admin=%s、%s）", r["is_admin"], short(r["status"]))
	case "user_invites":
		return fmt.Sprintf("（is_admin=%s、%s 建立）", r["is_admin"], short(r["created_by"]))
	case "tasks":
		return fmt.Sprintf("（%s、%s）", short(r["status"]), short(r["schedule"]))
	}
	return ""
}

func writeCounts(b *strings.Builder, s *snapshot) {
	parts := make([]string, len(tables))
	for i, t := range tables {
		parts[i] = fmt.Sprintf("%s %d", t.name, len(s.Tables[t.name]))
	}
	b.WriteString(strings.Join(parts, "、"))
}

func admins(s *snapshot) []string {
	var names []string
	for _, u := range s.Tables["users"] {
		if u["is_admin"] == "true" {
			names = append(names, short(u["user_name"]))
		}
	}
	slices.Sort(names)
	if len(names) > 30 {
		names = append(names[:30], fmt.Sprintf("…共 %d 人", len(names)))
	}
	return names
}

// unquote JSON 字串取內容，其他型別（數字、布林、null）用原文
func unquote(v string) string {
	var s string
	if json.Unmarshal([]byte(v), &s) == nil && v != "null" {
		return s
	}
	return v
}

// short 去掉換行（避免被改過的名稱偽造訊息內容）並限制長度
func short(v string) string {
	s := []rune(strings.Join(strings.Fields(unquote(v)), " "))
	if len(s) > 60 {
		return string(s[:60]) + "…"
	}
	return string(s)
}
