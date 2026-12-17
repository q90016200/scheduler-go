package controllers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/q90016200/scheduler-go/config"
	"github.com/q90016200/scheduler-go/internal/app"
	"github.com/q90016200/scheduler-go/internal/middleware"
	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/q90016200/scheduler-go/internal/services"
	"github.com/q90016200/scheduler-go/pkg/response"
	"golang.org/x/crypto/bcrypt"
)

type AuthController struct {
	services *app.AppServices
}

func NewAuthController(services *app.AppServices) *AuthController {
	return &AuthController{services: services}
}

func (ctrl *AuthController) LoginHandler(c *gin.Context) {
	var input struct {
		UserName string `json:"user_name" validate:"required"`
		Password string `json:"password" validate:"required"`
	}
	if !bindJSON(c, &input) {
		return
	}

	user, err := ctrl.services.AuthService.Authenticate(input.UserName, input.Password, c.ClientIP())
	if err != nil {
		switch {
		case errors.Is(err, services.ErrLoginLocked):
			response.Fail(c, http.StatusTooManyRequests, "嘗試次數過多，請 15 分鐘後再試", nil)
		case errors.Is(err, services.ErrUserDisabled):
			response.Fail(c, http.StatusUnauthorized, "帳號已停用", nil)
		case errors.Is(err, services.ErrInvalidCredentials):
			response.Fail(c, http.StatusUnauthorized, "使用者名稱或密碼錯誤", nil)
		default:
			failInternal(c, err, "登入失敗")
		}
		return
	}

	if !ctrl.startSession(c, user.ID) {
		return
	}
	response.Success(c, user, "登入成功")
}

func (ctrl *AuthController) LogoutHandler(c *gin.Context) {
	if token, err := c.Cookie(middleware.SessionCookie); err == nil && token != "" {
		if err := ctrl.services.AuthService.DeleteSession(token); err != nil {
			failInternal(c, err, "登出失敗")
			return
		}
	}
	setSessionCookie(c, "", -1)
	response.Success(c, gin.H{}, "登出成功")
}

// MeHandler 取得目前登入使用者（含 is_admin，前端靠它決定要不要顯示管理功能）
func (ctrl *AuthController) MeHandler(c *gin.Context) {
	response.Success(c, middleware.CurrentUser(c), "成功")
}

// ChangePasswordHandler 改自己的密碼：要舊密碼；成功後其他裝置全部登出，這個裝置換一個新 session
func (ctrl *AuthController) ChangePasswordHandler(c *gin.Context) {
	var req models.ChangePasswordReq
	if !bindJSON(c, &req) {
		return
	}
	user := middleware.CurrentUser(c)
	if err := ctrl.services.AuthService.ChangeOwnPassword(user, req.OldPassword, req.NewPassword); err != nil {
		switch {
		case errors.Is(err, services.ErrInvalidCredentials):
			response.Fail(c, http.StatusBadRequest, "舊密碼錯誤", nil)
		case errors.Is(err, bcrypt.ErrPasswordTooLong):
			response.Fail(c, http.StatusBadRequest, "密碼不能超過 72 bytes", nil)
		default:
			failInternal(c, err, "變更密碼失敗")
		}
		return
	}
	if !ctrl.startSession(c, user.ID) {
		return
	}
	response.Success(c, gin.H{}, "密碼已變更")
}

// startSession 建立 session 並寫 cookie；失敗時已寫好 500 回應，回傳 false
func (ctrl *AuthController) startSession(c *gin.Context, userID string) bool {
	token, err := ctrl.services.AuthService.CreateSession(userID, c.ClientIP(), c.Request.UserAgent())
	if err != nil {
		failInternal(c, err, "無法建立登入狀態")
		return false
	}
	setSessionCookie(c, token, config.AppConfig.SessionMaxAgeSeconds)
	return true
}

// setSessionCookie 不設 Domain（只給目前這個主機）；HttpOnly 讓 JS 讀不到；SameSite=Lax 擋大部分跨站請求
func setSessionCookie(c *gin.Context, token string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     middleware.SessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   config.AppConfig.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}
