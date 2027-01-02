package scheduler

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/q90016200/scheduler-go/internal/ssrf"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// 回歸：commit 後重讀 DB 失敗時要移除舊排程，reconcile 才會看到差異並補回新設定；
// 留著的話兩邊 id 都在，舊的 schedule/endpoint 會一直跑到服務重啟
func TestSyncTaskDropsEntryWhenReadFails(t *testing.T) {
	conn, err := sql.Open("pgx", "host=127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close() // 之後每個查詢都會失敗
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	cs := newTestScheduler()
	cs.db = db
	task := &models.Task{ID: "t", Type: "http", Schedule: "* * * * *", Status: models.STATUS_ENABLED}
	if err := cs.applyLocked(task.ID, task); err != nil {
		t.Fatal(err)
	}
	if err := SyncTask(cs, task.ID); err == nil {
		t.Fatal("DB 讀不到應該回錯")
	}
	if cs.jobCount() != 0 || len(cs.Cron.Entries()) != 0 {
		t.Fatal("舊排程還在")
	}
}

// 回歸：轉址到別的主機時不能把自訂 header（X-Api-Key、簽名）帶過去；標準庫只會拿掉 Authorization 與 Cookie
func TestRedirectDropsHeadersAcrossHosts(t *testing.T) {
	var got http.Header
	dst := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.Header }))
	defer dst.Close()
	otherHost := strings.Replace(dst.URL, "127.0.0.1", "localhost", 1)
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/same" {
			http.Redirect(w, r, "/end", http.StatusFound)
		} else if r.URL.Path == "/end" {
			got = r.Header
		} else {
			http.Redirect(w, r, otherHost, http.StatusFound)
		}
	}))
	defer src.Close()
	t.Cleanup(func() { _ = ssrf.SetAllowlist(nil) })
	if err := ssrf.SetAllowlist([]string{"127.0.0.1", "::1"}); err != nil {
		t.Fatal(err)
	}
	client := newSSRFGuardedRestyClient()
	for path, want := range map[string]string{"/other": "", "/same": "secret-key"} {
		got = nil
		if _, err := client.R().SetHeader("X-Api-Key", "secret-key").Get(src.URL + path); err != nil {
			t.Fatal(err)
		}
		if got == nil || got.Get("X-Api-Key") != want {
			t.Errorf("%s: X-Api-Key = %q，要 %q", path, got.Get("X-Api-Key"), want)
		}
	}
}

// 回歸：連線失敗的錯誤會進 Telegram，不能帶完整網址（query 可能有 token）
func TestHTTPErrorOmitsURL(t *testing.T) {
	cs := newTestScheduler()
	task := &models.Task{Type: "http", Method: "GET", Endpoint: "http://127.0.0.1:1/p?token=SECRET"}
	status, _, errMsg, retryable := cs.doHTTPAttempt(context.Background(), task, nil)
	if status != models.EXEC_STATUS_FAILED || !retryable || strings.Contains(errMsg, "SECRET") || !strings.Contains(errMsg, "127.0.0.1:1") {
		t.Fatalf("status=%s retryable=%v err=%q", status, retryable, errMsg)
	}
}

// 回歸：時區後面還沒打空白時 robfig/cron 會 panic（slice out of range）
func TestNextRunsTimezoneOnly(t *testing.T) {
	for _, s := range []string{"CRON_TZ=Asia/Tokyo", "TZ=", "CRON_TZ="} {
		if _, err := NextRuns(s, time.Now(), 1); err == nil {
			t.Errorf("%q 應該回錯", s)
		}
	}
}
