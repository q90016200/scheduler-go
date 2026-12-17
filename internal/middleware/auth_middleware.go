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

// ctxUserKey gin context 裡放目前登入使用者（*models.User）的 key
const ctxUserKey = "currentUser"

// RequireAuth 用 session cookie 找出目前使用者，找不到就 401。
// 帳號停用、session 過期都在 SessionUser 的同一個查詢裡擋掉
func RequireAuth(services *app.AppServices) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, err := c.Cookie(SessionCookie)
		if err != nil || token == "" {
			response.Fail(c, http.StatusUnauthorized, "未登入", nil)
			return
		}
		user, err := services.AuthService.SessionUser(token)
		if err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				logger.WithTrace(c).Error(err.Error())
			}
			response.Fail(c, http.StatusUnauthorized, "未登入或登入已過期", nil)
			return
		}
		c.Set(ctxUserKey, user)
		c.Next()
	}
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

// CurrentUser 取得 RequireAuth 放進 context 的使用者；沒經過 RequireAuth 時回 nil
func CurrentUser(c *gin.Context) *models.User {
	v, ok := c.Get(ctxUserKey)
	if !ok {
		return nil
	}
	u, _ := v.(*models.User)
	return u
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
