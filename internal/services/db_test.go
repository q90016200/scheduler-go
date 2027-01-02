package services

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/q90016200/scheduler-go/config"
	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/q90016200/scheduler-go/internal/scheduler"
	"github.com/q90016200/scheduler-go/internal/ssrf"
	"github.com/q90016200/scheduler-go/internal/testpg"
	applog "github.com/q90016200/scheduler-go/pkg/logger"
	"github.com/sirupsen/logrus"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 需要真的 PostgreSQL 的回歸測試；共用一個 DB，每個子測試用自己的資料
func TestWithPostgres(t *testing.T) {
	applog.Log = logrus.New() // 被取消的那次寫紀錄會失敗並記 log
	applog.Log.SetOutput(io.Discard)
	db, err := gorm.Open(postgres.Open(testpg.DSN(t)), &gorm.Config{TranslateError: true, Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.Session{}, &models.Task{}, &models.TaskGroup{}, &models.TaskExecutionLog{}); err != nil {
		t.Fatal(err)
	}

	t.Run("兩個管理員同時互相停用只會成功一個", func(t *testing.T) {
		s := NewUserService(db)
		for round := range 20 {
			db.Exec("DELETE FROM users")
			db.Create(&[]models.User{{ID: "a", UserName: "a", IsAdmin: true, Status: "enabled"}, {ID: "b", UserName: "b", IsAdmin: true, Status: "enabled"}})
			var wg sync.WaitGroup
			var rejected atomic.Int32
			for _, id := range []string{"a", "b"} {
				wg.Go(func() {
					if errors.Is(s.UpdateUserStatus(id, models.STATUS_DISABLED), ErrLastAdmin) {
						rejected.Add(1)
					}
				})
			}
			wg.Wait()
			if rejected.Load() != 1 {
				t.Fatalf("第 %d 輪：擋下 %d 個，要 1", round, rejected.Load())
			}
		}
	})

	t.Run("只重設密碼不會動到狀態與角色", func(t *testing.T) {
		db.Exec("DELETE FROM users")
		db.Create(&[]models.User{{ID: "a", UserName: "a", IsAdmin: true, Status: "enabled"}, {ID: "b", UserName: "b", IsAdmin: true, Status: "disabled"}})
		u, err := NewUserService(db).UpdateUser("b", models.UpdateUserReq{Password: "0123456789"})
		if err != nil || !u.IsAdmin || u.Status != "disabled" {
			t.Fatalf("%+v %v", u, err)
		}
	})

	t.Run("管理員編輯使用者不會蓋掉同時改好的密碼", func(t *testing.T) {
		db.Exec("DELETE FROM users")
		db.Create(&models.User{ID: "a", UserName: "a", IsAdmin: true, Status: "enabled", Password: "old"})
		tx := db.Begin()
		tx.Exec("UPDATE users SET password = 'new' WHERE id = 'a'")
		done := make(chan error)
		go func() {
			_, err := NewUserService(db).UpdateUser("a", models.UpdateUserReq{Status: "enabled"})
			done <- err
		}()
		time.Sleep(200 * time.Millisecond) // 等它讀到（或卡在）這一列
		tx.Commit()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		var u models.User
		if db.First(&u, "id = 'a'"); u.Password != "new" {
			t.Fatalf("密碼被蓋回 %q", u.Password)
		}
	})

	t.Run("帳號不存在也要算一次 bcrypt", func(t *testing.T) {
		dummyHash() // 第一次產生雜湊的時間不算
		start := time.Now()
		if _, err := NewAuthService(db).checkPassword("nobody", "x"); err != ErrInvalidCredentials {
			t.Fatal(err)
		}
		if d := time.Since(start); d < 15*time.Millisecond { // bcrypt 約 50ms，只查 DB 約 1ms
			t.Fatalf("只花 %v，看得出帳號不存在", d)
		}
	})

	t.Run("User-Agent 截斷在字中間也能登入", func(t *testing.T) {
		config.AppConfig = config.Config{SessionMaxAgeSeconds: 60}
		db.Exec("DELETE FROM users")
		db.Create(&models.User{ID: "a", UserName: "a", Status: "enabled"})
		if _, err := NewAuthService(db).CreateSession(&models.User{ID: "a"}, "ok", "", strings.Repeat("中", 100)+"a"+strings.Repeat("中", 100)); err != nil {
			t.Fatal(err)
		}
		if _, err := NewAuthService(db).CreateSession(&models.User{ID: "a"}, "ok", "", "a"+strings.Repeat("中", 100)); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("使用者分頁不重複不遺漏", func(t *testing.T) {
		db.Exec("DELETE FROM users")
		for i := range 9 {
			db.Create(&models.User{ID: fmt.Sprint(i), UserName: fmt.Sprint("u", i), Status: "enabled"})
		}
		db.Exec("UPDATE users SET status = 'disabled' WHERE id IN ('0','3')") // 改過的列實體位置會移到後面
		s, got := NewUserService(db), ""
		for off := 0; off < 9; off += 3 {
			users, _, err := s.ListUsers("", 3, off)
			if err != nil {
				t.Fatal(err)
			}
			for _, u := range users {
				got += u.ID
			}
		}
		if got != "012345678" {
			t.Fatalf("順序 %s", got)
		}
	})

	t.Run("刪除任務會停掉進行中的立即執行", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
		defer srv.Close()
		t.Cleanup(func() { _ = ssrf.SetAllowlist(nil) })
		_ = ssrf.SetAllowlist([]string{"127.0.0.1"})
		cs := scheduler.NewCronScheduler(db)
		s := NewTaskService(db, cs)
		task, err := s.CreateTask(models.CreateTaskReq{Name: "x", Type: "http", EndPoint: srv.URL, Method: "GET", Schedule: "0 0 1 1 *", Status: "disabled"}, "a")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.RunTaskNow(task.ID, 1000, 100); err != nil {
			t.Fatal(err)
		}
		for hits.Load() == 0 {
			time.Sleep(5 * time.Millisecond)
		}
		if _, err := s.DeleteTask(task.ID); err != nil {
			t.Fatal(err)
		}
		for end := time.Now().Add(3 * time.Second); len(scheduler.ActiveBatches(cs)) > 0; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("任務刪掉了，批次還在跑")
			}
		}
	})

	t.Run("把通知門檻調到目前失敗次數以下仍會通知", func(t *testing.T) {
		t.Cleanup(func() { _ = ssrf.SetAllowlist(nil) })
		_ = ssrf.SetAllowlist([]string{"127.0.0.1"})
		s := NewTaskService(db, scheduler.NewCronScheduler(db))
		req := models.CreateTaskReq{Name: "x", Type: "http", EndPoint: "http://127.0.0.1:1", Method: "GET", Schedule: "0 0 1 1 *", Status: "disabled"}
		task, err := s.CreateTask(req, "a")
		if err != nil {
			t.Fatal(err)
		}
		db.Exec("UPDATE tasks SET consecutive_failures = 5 WHERE id = ?", task.ID)
		req.NotifyFailThreshold = 3
		if task, err = s.UpdateTask(task.ID, req, "a"); err != nil || task.ConsecutiveFailures != 2 {
			t.Fatalf("連續失敗數 %d，要 2（下次失敗剛好到門檻）%v", task.ConsecutiveFailures, err)
		}
	})
}

func TestStreakForThreshold(t *testing.T) {
	for _, c := range []struct{ streak, old, new, want int }{
		{5, 0, 3, 2},  // 原本不通知
		{5, 10, 3, 2}, // 還沒到舊門檻
		{3, 10, 3, 2}, // 剛好相等：下次會變 4，一樣錯過
		{5, 3, 2, 5},  // 已經通知過，不重發
		{5, 3, 3, 5},  // 沒改
		{2, 0, 3, 2},
		{5, 10, 0, 5},
	} {
		if got := streakForThreshold(c.streak, c.old, c.new); got != c.want {
			t.Errorf("%+v: got %d", c, got)
		}
	}
}
