package router

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/q90016200/scheduler-go/config"
	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/q90016200/scheduler-go/internal/testpg"
	applog "github.com/q90016200/scheduler-go/pkg/logger"
	"github.com/sirupsen/logrus"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 流程測試（*_flow_test.go）共用：真的路由 + 真的 PostgreSQL

const testPW = "Abcdef123456!"

// client 一個瀏覽器：記住 session cookie
type client struct {
	t      *testing.T
	h      http.Handler
	cookie string
}

// do 送請求、檢查狀態碼，回傳 data（陣列放在 "list"）
func (c *client) do(method, path, body string, want int) map[string]any {
	c.t.Helper()
	req := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
	if c.cookie != "" {
		req.AddCookie(&http.Cookie{Name: "session", Value: c.cookie})
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, req)
	for _, ck := range w.Result().Cookies() {
		if ck.Name == "session" {
			c.cookie = ck.Value
			if !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode {
				c.t.Errorf("cookie 屬性不對：%+v", ck)
			}
		}
	}
	if w.Code != want {
		c.t.Fatalf("%s %s：得到 %d，要 %d：%s", method, path, w.Code, want, w.Body)
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &env)
	var data map[string]any
	if json.Unmarshal(env.Data, &data) != nil {
		var list []any
		_ = json.Unmarshal(env.Data, &list)
		data = map[string]any{"list": list}
	}
	return data
}

// flowDB 開一個建好表的空資料庫，並設好測試用的設定；沒裝 PostgreSQL 就跳過
func flowDB(t *testing.T) *gorm.DB {
	t.Helper()
	gin.SetMode(gin.TestMode)
	oldCfg, oldLog := config.AppConfig, applog.Log
	t.Cleanup(func() { config.AppConfig, applog.Log = oldCfg, oldLog })
	config.AppConfig = config.Config{AppSecret: "0123456789abcdef0123456789abcdef", SessionMaxAgeSeconds: 3600}
	applog.Log = logrus.New()
	applog.Log.SetOutput(io.Discard)
	db, err := gorm.Open(postgres.Open(testpg.DSN(t)), &gorm.Config{TranslateError: true, Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.Session{}, &models.UserTOTP{}, &models.RecoveryCode{}, &models.AllowedTarget{},
		&models.UserInvite{}, &models.Passkey{}, &models.Task{}, &models.TaskGroup{}, &models.TaskExecutionLog{}); err != nil {
		t.Fatal(err)
	}
	return db
}
