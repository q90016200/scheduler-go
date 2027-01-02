package services

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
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

// 兩個請求交錯的回歸測試。用 gorm callback 把第二個請求插在第一個「剛讀完 DB」的位置，每次都會重現，不靠運氣
func TestRaces(t *testing.T) {
	oldCfg, oldLog := config.AppConfig, applog.Log
	t.Cleanup(func() { config.AppConfig, applog.Log = oldCfg, oldLog; _ = ssrf.SetAllowlist(nil) })
	config.AppConfig = config.Config{AppSecret: "0123456789abcdef0123456789abcdef", SessionMaxAgeSeconds: 3600}
	applog.Log = logrus.New()
	applog.Log.SetOutput(io.Discard)
	db, err := gorm.Open(postgres.Open(testpg.DSN(t)), &gorm.Config{TranslateError: true, Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.Session{}, &models.UserTOTP{}, &models.RecoveryCode{}, &models.Passkey{},
		&models.AllowedTarget{}, &models.Task{}, &models.TaskGroup{}, &models.TaskExecutionLog{}); err != nil {
		t.Fatal(err)
	}
	// afterRead 下一次查 table 完成後執行 f（只一次）
	afterRead := func(t *testing.T, table string, f func()) {
		var fired atomic.Bool
		_ = db.Callback().Query().After("gorm:query").Register("race", func(tx *gorm.DB) {
			if tx.Statement.Table == table && fired.CompareAndSwap(false, true) {
				f()
			}
		})
		t.Cleanup(func() {
			_ = db.Callback().Query().Remove("race")
			if !fired.Load() {
				t.Error("沒有插到第二個請求，這個測試沒有測到東西")
			}
		})
	}
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	t.Run("新增後重載途中被刪掉的目標不會繼續放行", func(t *testing.T) {
		s := NewAllowedTargetService(db)
		done := make(chan error, 1)
		afterRead(t, "allowed_targets", func() {
			go func() { // 另一個管理員；刪除本身會成功，它的 Reload 要排在後面
				var r models.AllowedTarget
				db.Session(&gorm.Session{NewDB: true}).Raw("SELECT * FROM allowed_targets").Scan(&r)
				_, err := s.Delete(fmt.Sprint(r.ID))
				done <- err
			}()
			time.Sleep(200 * time.Millisecond)
		})
		_, err := s.Create(models.CreateAllowedTargetReq{Pattern: "x.example.com"}, "a")
		must(t, err)
		must(t, <-done)
		if ssrf.LikelyAllowed("x.example.com") {
			t.Fatal("DB 已刪除，記憶體仍放行")
		}
	})

	t.Run("立即執行讀到任務後任務被刪，不會呼叫目標", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
		defer srv.Close()
		must(t, ssrf.SetAllowlist([]string{"127.0.0.1"}))
		s := NewTaskService(db, scheduler.NewCronScheduler(db))
		must(t, db.Create(&models.Task{ID: "t", Name: "t", Type: "http", Method: "GET", Endpoint: srv.URL, Schedule: "0 0 1 1 *", Status: "disabled", Headers: "{}"}).Error)
		afterRead(t, "tasks", func() {
			if _, err := s.DeleteTask("t"); err != nil {
				t.Error(err)
			}
		})
		if _, err := s.RunTaskNow("t", 3, 100); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Errorf("err = %v，要 ErrRecordNotFound", err)
		}
		time.Sleep(300 * time.Millisecond)
		if n := hits.Load(); n != 0 {
			t.Errorf("刪除後仍呼叫目標 %d 次", n)
		}
		if bs := scheduler.ActiveBatches(s.cronScheduler); len(bs) != 0 {
			t.Errorf("批次沒清掉：%+v", bs)
		}
	})

	auth, mfa := NewAuthService(db), NewMFAService(db)
	// newUser 建一個綁好 2FA 的使用者與等輸入驗證碼的 session
	newUser := func(t *testing.T, id, state string) (*models.User, *models.Session, string) {
		u := &models.User{ID: id, UserName: id, Password: "hash", Status: "enabled"}
		must(t, db.Create(u).Error)
		k, err := totp.Generate(totp.GenerateOpts{Issuer: "x", AccountName: id})
		must(t, err)
		enc, err := models.EncryptTOTPSecret(k.Secret())
		must(t, err)
		if state != models.MFA_NEED_ENROLL {
			must(t, db.Create(&models.UserTOTP{UserID: id, SecretEnc: enc}).Error)
		}
		tok, err := auth.CreateSession(u, state, "", "")
		must(t, err)
		if state == models.MFA_NEED_ENROLL {
			must(t, db.Model(&models.Session{}).Where("user_id = ?", id).Update("pending_totp", enc).Error)
		}
		sess, err := auth.LoadSession(tok)
		must(t, err)
		return u, sess, k.Secret()
	}
	noSession := func(t *testing.T, id string) {
		t.Helper()
		var n int64
		must(t, db.Model(&models.Session{}).Where("user_id = ?", id).Count(&n).Error)
		if n != 0 {
			t.Errorf("還有 %d 個 session", n)
		}
	}

	t.Run("驗證碼通過後 session 被撤銷，就拿不到完整登入", func(t *testing.T) {
		_, sess, _ := newUser(t, "u1", models.MFA_NEED_VERIFY)
		must(t, mfa.Reset("u1"))
		if _, err := auth.RotateSession(sess, models.MFA_OK, "", ""); !errors.Is(err, ErrSessionRevoked) {
			t.Errorf("err = %v", err)
		}
		noSession(t, "u1")
	})

	t.Run("換 session 途中重設 2FA，新的 session 也會被清掉", func(t *testing.T) {
		_, sess, _ := newUser(t, "u2", models.MFA_NEED_VERIFY)
		done := make(chan error, 1)
		afterRead(t, "users", func() { // RotateSession 已鎖住使用者
			go func() { done <- mfa.Reset("u2") }()
			time.Sleep(200 * time.Millisecond)
		})
		_, err := auth.RotateSession(sess, models.MFA_OK, "", "")
		must(t, err)
		must(t, <-done)
		noSession(t, "u2")
	})

	t.Run("passkey 驗證後 2FA 被重設，拿不到 session", func(t *testing.T) {
		u, _, _ := newUser(t, "u6", models.MFA_NEED_VERIFY)
		must(t, db.Create(&models.Passkey{ID: "pk", UserID: "u6", Credential: "{}"}).Error)
		_, err := auth.CreatePasskeySession(u, "pk", "", "")
		must(t, err)
		must(t, mfa.Reset("u6"))
		if _, err := auth.CreatePasskeySession(u, "pk", "", ""); !errors.Is(err, ErrSessionRevoked) {
			t.Errorf("err = %v", err)
		}
		noSession(t, "u6")
	})

	t.Run("密碼驗證後被改掉，舊密碼拿不到 session", func(t *testing.T) {
		u, _, _ := newUser(t, "u3", models.MFA_NEED_VERIFY)
		must(t, db.Model(&models.User{}).Where("id = ?", "u3").Update("password", "new").Error)
		if _, err := auth.CreateSession(u, models.MFA_NEED_VERIFY, "", ""); !errors.Is(err, ErrSessionRevoked) {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("確認綁定途中 session 被撤銷，驗證器不會綁上去", func(t *testing.T) {
		_, sess, secret := newUser(t, "u4", models.MFA_NEED_ENROLL)
		must(t, mfa.Reset("u4"))
		code, _ := totp.GenerateCode(secret, time.Now())
		if _, err := mfa.ConfirmEnroll(sess, code); !errors.Is(err, ErrSessionRevoked) {
			t.Errorf("err = %v", err)
		}
		if has, _ := mfa.HasTOTP("u4"); has {
			t.Error("驗證器被綁上去了")
		}
	})

	t.Run("讀到舊密鑰後換綁，舊手機的碼不會通過", func(t *testing.T) {
		_, _, secret := newUser(t, "u5", models.MFA_NEED_VERIFY)
		now := time.Now()
		code, _ := totp.GenerateCode(secret, now.Add(30*time.Second)) // 舊手機時鐘快一格
		m := NewMFAService(db)
		m.now = func() time.Time { return now }
		afterRead(t, "user_totps", func() {
			must(t, db.Session(&gorm.Session{NewDB: true}).Exec("UPDATE user_totps SET secret_enc = 'new', last_used_step = ? WHERE user_id = 'u5'", now.Unix()/totpPeriod).Error)
		})
		if _, err := m.Verify("u5", code); !errors.Is(err, ErrInvalidMFACode) {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("只改群組狀態不動名稱與描述，停用時連動停用任務", func(t *testing.T) {
		s := NewTaskService(db, scheduler.NewCronScheduler(db))
		must(t, db.Create(&models.TaskGroup{ID: "g", Name: "甲", Description: "d", Status: "enabled"}).Error)
		gid := "g"
		must(t, db.Create(&models.Task{ID: "gt", Name: "gt", GroupID: &gid, Type: "http", Method: "GET", Endpoint: "http://x", Schedule: "0 0 1 1 *", Status: "enabled", Headers: "{}"}).Error)
		g, err := s.UpdateTaskGroupStatus("g", "disabled", "bob")
		must(t, err)
		if g.Name != "甲" || g.Description != "d" || g.Status != "disabled" || g.UpdatedBy != "bob" {
			t.Errorf("%+v", g)
		}
		if task, _ := s.GetTask("gt"); task.Status != "disabled" {
			t.Errorf("任務 status = %s", task.Status)
		}
		if _, err := s.UpdateTaskGroupStatus("none", "enabled", "bob"); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Errorf("err = %v", err)
		}
	})
}
