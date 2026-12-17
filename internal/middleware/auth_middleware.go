package middleware

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/q90016200/scheduler-go/internal/app"
	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/q90016200/scheduler-go/pkg/logger"
	"github.com/q90016200/scheduler-go/pkg/response"
	"gorm.io/gorm"
)

// SessionCookie 登入 session 的 cookie 名稱
const SessionCookie = "session"

// ctxSessionKey gin context 裡放目前 session（*models.Session，含 User）的 key
const ctxSessionKey = "currentSession"

// RequireSession 有任何有效 session 就放行（包含「密碼對了、兩步驟驗證還沒過」）。
// 只給兩步驟驗證/綁定相關的路由用；一般 API 用 RequireAuth
func RequireSession(services *app.AppServices) gin.HandlerFunc {
	return func(c *gin.Context) {
		if loadSession(c, services) {
			c.Next()
		}
	}
}

// RequireAuth 必須是完整登入（密碼 + 兩步驟驗證都過了）的 session。
// 帳號停用、session 過期都在 LoadSession 的同一個查詢裡擋掉
func RequireAuth(services *app.AppServices) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !loadSession(c, services) {
			return
		}
		if CurrentSession(c).MFAState != models.MFA_OK {
			response.Fail(c, http.StatusUnauthorized, "需要完成兩步驟驗證", nil)
			return
		}
		c.Next()
	}
}

// loadSession 讀 cookie 找 session 放進 context；失敗時已寫好 401 並 abort，回傳 false
func loadSession(c *gin.Context, services *app.AppServices) bool {
	token, err := c.Cookie(SessionCookie)
	if err != nil || token == "" {
		response.Fail(c, http.StatusUnauthorized, "未登入", nil)
		return false
	}
	sess, err := services.AuthService.LoadSession(token)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			logger.WithTrace(c).Error(err.Error())
		}
		response.Fail(c, http.StatusUnauthorized, "未登入或登入已過期", nil)
		return false
	}
	c.Set(ctxSessionKey, sess)
	return true
}

// RequireAdmin 必須掛在 RequireAuth 之後
func RequireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		if u := CurrentUser(c); u == nil || !u.IsAdmin {
			response.Fail(c, http.StatusForbidden, "需要管理員權限", nil)
			return
		}
		c.Next()
	}
}

// CurrentSession 取得 RequireSession 放進 context 的 session；沒經過時回 nil
func CurrentSession(c *gin.Context) *models.Session {
	v, ok := c.Get(ctxSessionKey)
	if !ok {
		return nil
	}
	s, _ := v.(*models.Session)
	return s
}

// CurrentUser 目前 session 的使用者；沒經過 RequireSession 時回 nil
func CurrentUser(c *gin.Context) *models.User {
	if s := CurrentSession(c); s != nil {
		return &s.User
	}
	return nil
}

// CrossOriginProtection 擋跨站的寫入請求（CSRF）。用標準庫 http.CrossOriginProtection：
// 看 Sec-Fetch-Site，舊瀏覽器退回比對 Origin 與 Host；GET/HEAD/OPTIONS 一律放行
func CrossOriginProtection() gin.HandlerFunc {
	cop := http.NewCrossOriginProtection()
	return func(c *gin.Context) {
		if err := cop.Check(c.Request); err != nil {
			response.Fail(c, http.StatusForbidden, "拒絕跨站請求", nil)
			return
		}
		c.Next()
	}
}
