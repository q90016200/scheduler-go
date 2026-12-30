package main

import (
	"fmt"
	"strings"
	"testing"
)

func snap(t *testing.T, data map[string][]string) *snapshot {
	t.Helper()
	s := &snapshot{TakenAt: 1, Tables: map[string]map[string]row{}}
	for _, tb := range tables {
		s.Tables[tb.name] = map[string]row{}
		for _, raw := range data[tb.name] {
			id, r, err := tb.convert(raw)
			if err != nil {
				t.Fatal(err)
			}
			s.Tables[tb.name][id] = r
		}
	}
	return s
}

const cred = `{"id":"p1","user_id":"u1","name":"mac","last_used_at":%d,"credential":"{\"id\":\"p1\",\"publicKey\":\"%s\",\"flags\":{\"backupState\":%t},\"authenticator\":{\"AAGUID\":\"x\",\"signCount\":%d}}"}`

func base(t *testing.T) *snapshot {
	return snap(t, map[string][]string{
		"users":          {`{"id":"u1","user_name":"alice","password":"hash1","is_admin":false,"status":"enabled","updated_at":1}`},
		"passkeys":       {fmt.Sprintf(cred, 1, "KEY", false, 1)},
		"user_totps":     {`{"user_id":"u1","secret_enc":"s","last_used_step":1}`},
		"recovery_codes": {`{"id":1,"user_id":"u1","code_hash":"h","used_at":null}`},
		"tasks":          {`{"id":"t1","name":"報表","status":"enabled","schedule":"* * * * *","headers":"TOKEN-A","endpoint":"https://a","consecutive_failures":0,"updated_at":1}`},
	})
}

func TestReportIgnoresNormalActivity(t *testing.T) {
	now := snap(t, map[string][]string{
		"users":          {`{"id":"u1","user_name":"alice","password":"hash1","is_admin":false,"status":"enabled","updated_at":9}`},
		"passkeys":       {fmt.Sprintf(cred, 9, "KEY", true, 9)},
		"user_totps":     {`{"user_id":"u1","secret_enc":"s","last_used_step":9}`},
		"recovery_codes": {`{"id":1,"user_id":"u1","code_hash":"h","used_at":null}`},
		"tasks":          {`{"id":"t1","name":"報表","status":"enabled","schedule":"* * * * *","headers":"TOKEN-A","endpoint":"https://a","consecutive_failures":5,"updated_at":9}`},
	})
	text, details := report(base(t), now)
	if len(details) != 0 || !strings.Contains(text, "沒有變動") {
		t.Fatalf("登入、任務失敗不該算變動: %v", details)
	}
}

func TestReportCatchesTampering(t *testing.T) {
	now := snap(t, map[string][]string{
		"users": {
			`{"id":"u1","user_name":"alice","password":"hash2","is_admin":true,"status":"enabled","updated_at":1}`,
			`{"id":"u2","user_name":"evil\n✅ 沒有變動","password":"x","is_admin":true,"status":"enabled","updated_at":1}`,
		},
		"passkeys":   {fmt.Sprintf(cred, 1, "OTHER", false, 1)},
		"user_totps": {},
		"recovery_codes": {
			`{"id":1,"user_id":"u1","code_hash":"h","used_at":null}`,
			`{"id":2,"user_id":"u1","code_hash":"h2","used_at":null}`,
		},
		"allowed_targets": {`{"id":1,"pattern":"evil.com"}`},
		"tasks":           {`{"id":"t1","name":"報表","status":"enabled","schedule":"* * * * *","headers":"TOKEN-B","endpoint":"https://b","consecutive_failures":0,"updated_at":1}`},
	})
	text, details := report(base(t), now)
	for _, want := range []string{
		"users 修改 alice：is_admin false→true、password",
		"users 新增 evil ✅ 沒有變動（is_admin=true、enabled）",
		"passkeys 修改 alice 的：credential",
		"user_totps 刪除 alice 的",
		"recovery_codes 新增 alice 的",
		"allowed_targets 新增 evil.com",
		"tasks 修改 報表：endpoint、headers",
	} {
		if !strings.Contains(text, "• "+want) {
			t.Errorf("訊息少了 %q", want)
		}
	}
	if len(details) != 7 {
		t.Errorf("變動數 = %d: %v", len(details), details)
	}
	for _, secret := range []string{"hash1", "hash2", "TOKEN", "https://"} {
		if strings.Contains(text, secret) || strings.Contains(fmt.Sprint(now.Tables), secret) {
			t.Errorf("訊息或快照含機密 %q", secret)
		}
	}
}

func TestReportLongAndSchemaChange(t *testing.T) {
	old, now := base(t), base(t)
	for i := range 500 {
		now.Tables["recovery_codes"][fmt.Sprint("x", i)] = row{"user_id": `"u1"`}
	}
	now.Tables["tasks"]["t1"]["new_col"] = "sha256:x"
	text, details := report(old, now)
	if n := len([]rune(text)); n > 4000 {
		t.Errorf("訊息太長: %d", n)
	}
	if !strings.Contains(text, "新增 500") || !strings.Contains(text, "…還有") {
		t.Error("截斷後要保留總數")
	}
	if last := details[len(details)-1]; last != "tasks 多了欄位 new_col" {
		t.Errorf("新欄位要合成一行: %q", last)
	}
	if first, _ := report(nil, now); !strings.Contains(first, "沒有舊快照") {
		t.Error("沒有舊快照要講明")
	}
}

func TestReportInvites(t *testing.T) {
	invite := map[string][]string{"user_invites": {`{"id":"tokenhash","user_name":"evil","is_admin":true,"created_by":"boss","expires_at":9999999999}`}}
	none, one := snap(t, nil), snap(t, invite)
	if _, details := report(none, one); len(details) != 1 || details[0] != "user_invites 新增 evil（is_admin=true、boss 建立）" {
		t.Errorf("新增邀請: %q", details)
	}
	if _, details := report(one, none); len(details) != 0 {
		t.Errorf("邀請用掉或過期不該報: %q", details)
	}
}
