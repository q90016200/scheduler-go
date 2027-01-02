package controllers

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/q90016200/scheduler-go/config"
	"github.com/q90016200/scheduler-go/internal/app"
	"github.com/q90016200/scheduler-go/internal/middleware"
	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/q90016200/scheduler-go/internal/services"
	"github.com/q90016200/scheduler-go/pkg/logger"
	"github.com/q90016200/scheduler-go/pkg/response"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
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

	// 密碼對了只是第一關：已綁 2FA 的要輸入驗證碼，沒綁的要先去綁（強制）
	hasTOTP, err := ctrl.services.MFAService.HasTOTP(user.ID)
	if err != nil {
		failInternal(c, err, "登入失敗")
		return
	}
	state := models.MFA_NEED_ENROLL
	if hasTOTP {
		state = models.MFA_NEED_VERIFY
	}
	if !ctrl.startSession(c, user, state) {
		return
	}
	response.Success(c, newMeResp(user, state), "密碼正確，請完成兩步驟驗證")
}

// InviteCheckHandler 邀請頁先確認連結有效、顯示帳號名稱。token 放 body 不放網址，避免進 log
func (ctrl *AuthController) InviteCheckHandler(c *gin.Context) {
	var req models.InviteTokenReq
	if !bindJSON(c, &req) {
		return
	}
	inv, err := ctrl.services.UserService.PeekInvite(req.Token)
	if err != nil {
		failInvite(c, err)
		return
	}
	response.Success(c, gin.H{"user_name": inv.UserName, "expires_at": inv.ExpiresAt}, "成功")
}

// InviteAcceptHandler 用邀請設密碼、建立帳號，直接登入成「要綁 2FA」的狀態（跟第一次登入一樣強制綁定）
func (ctrl *AuthController) InviteAcceptHandler(c *gin.Context) {
	var req models.AcceptInviteReq
	if !bindJSON(c, &req) {
		return
	}
	user, err := ctrl.services.UserService.AcceptInvite(req.Token, req.Password)
	if err != nil {
		failInvite(c, err)
		return
	}
	securityNotify(c, "透過邀請建立了新帳號 %s%s", user.UserName, adminTag(user.IsAdmin))
	if !ctrl.startSession(c, user, models.MFA_NEED_ENROLL) {
		return
	}
	response.Success(c, newMeResp(user, models.MFA_NEED_ENROLL), "帳號已建立，請綁定兩步驟驗證")
}

func failInvite(c *gin.Context, err error) {
	switch {
	case errors.Is(err, services.ErrInviteInvalid):
		response.Fail(c, http.StatusNotFound, err.Error(), nil)
	case errors.Is(err, bcrypt.ErrPasswordTooLong):
		response.Fail(c, http.StatusBadRequest, "密碼不能超過 72 bytes", nil)
	case errors.Is(err, gorm.ErrDuplicatedKey):
		response.Fail(c, http.StatusConflict, "這個帳號名稱已經被使用，請管理員重新邀請", nil)
	default:
		failInternal(c, err, "邀請處理失敗")
	}
}

// meResp /auth/me 與登入的回應：使用者資料攤平，再加上 session 的兩步驟驗證狀態
type meResp struct {
	*models.User
	MFAState          string `json:"mfa_state"`
	RecoveryCodesLeft *int64 `json:"recovery_codes_left,omitempty"`
	Timezone          string `json:"timezone"` // 排程用的時區（TIMEZONE），畫面顯示用
}

func newMeResp(user *models.User, state string) meResp {
	return meResp{User: user, MFAState: state, Timezone: time.Local.String()}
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

// MeHandler 取得目前使用者（含 is_admin 與 mfa_state；前端靠它決定要導去哪裡、顯示哪些功能）。
// 掛在 RequireSession 下，兩步驟驗證還沒過也能呼叫
func (ctrl *AuthController) MeHandler(c *gin.Context) {
	sess := middleware.CurrentSession(c)
	resp := newMeResp(&sess.User, sess.MFAState)
	if sess.MFAState == models.MFA_OK {
		n, err := ctrl.services.MFAService.RecoveryCodesLeft(sess.UserID)
		if err != nil {
			failInternal(c, err, "取得使用者失敗")
			return
		}
		resp.RecoveryCodesLeft = &n
	}
	response.Success(c, resp, "成功")
}

// MFAVerifyHandler 已綁定 2FA 的使用者輸入驗證碼（或備用碼），成功就換成完整登入的新 session
func (ctrl *AuthController) MFAVerifyHandler(c *gin.Context) {
	sess := middleware.CurrentSession(c)
	if sess.MFAState != models.MFA_NEED_VERIFY {
		response.Fail(c, http.StatusConflict, "目前不需要輸入驗證碼", nil)
		return
	}
	var req models.MFACodeReq
	if !bindJSON(c, &req) {
		return
	}
	if !ctrl.checkMFA(c, sess, req.Code) {
		return
	}
	ctrl.services.AuthService.LoginCompleted(sess.User.UserName, c.ClientIP())
	if !ctrl.rotateSession(c, models.MFA_OK) {
		return
	}
	response.Success(c, newMeResp(&sess.User, models.MFA_OK), "登入成功")
}

// MFAEnrollStartHandler 產生新的 TOTP secret（QR code）。
// 第一次綁定（need_enroll）直接開始；已登入的人要換手機重新綁定，要再輸入一次密碼 + 目前的驗證碼
func (ctrl *AuthController) MFAEnrollStartHandler(c *gin.Context) {
	sess := middleware.CurrentSession(c)
	switch sess.MFAState {
	case models.MFA_NEED_ENROLL:
		// 半登入 session 只能用來「第一次」綁定；帳號已經綁好（別的地方綁的）就作廢這個 session
		has, err := ctrl.services.MFAService.HasTOTP(sess.UserID)
		if err != nil {
			failInternal(c, err, "無法產生驗證器設定")
			return
		}
		if has {
			ctrl.dropSession(c, sess)
			response.Fail(c, http.StatusConflict, services.ErrAlreadyEnrolled.Error(), nil)
			return
		}
	case models.MFA_OK:
		if !ctrl.reauth(c, sess) {
			return
		}
	default:
		response.Fail(c, http.StatusConflict, "請先完成兩步驟驗證", nil)
		return
	}
	info, err := ctrl.services.MFAService.StartEnroll(sess)
	if err != nil {
		failInternal(c, err, "無法產生驗證器設定")
		return
	}
	response.Success(c, info, "請用驗證器 App 掃描 QR code")
}

// MFAEnrollConfirmHandler 輸入一次驗證碼確認綁定，回傳備用碼（只顯示這一次）。
// 第一次綁定的 session 會換成完整登入
func (ctrl *AuthController) MFAEnrollConfirmHandler(c *gin.Context) {
	sess := middleware.CurrentSession(c)
	if sess.MFAState != models.MFA_NEED_ENROLL && sess.MFAState != models.MFA_OK {
		response.Fail(c, http.StatusConflict, "請先完成兩步驟驗證", nil)
		return
	}
	var req models.MFACodeReq
	if !bindJSON(c, &req) {
		return
	}
	release, ok := ctrl.services.AuthService.BeginAttempt(sess.User.UserName, c.ClientIP())
	if !ok {
		response.Fail(c, http.StatusTooManyRequests, "嘗試次數過多，請 15 分鐘後再試", nil)
		return
	}
	defer release()
	codes, err := ctrl.services.MFAService.ConfirmEnroll(sess, req.Code)
	if errors.Is(err, services.ErrAlreadyEnrolled) {
		ctrl.dropSession(c, sess)
		response.Fail(c, http.StatusConflict, err.Error(), nil)
		return
	}
	if errors.Is(err, services.ErrSessionRevoked) {
		finishSession(c, "", err)
		return
	}
	if errors.Is(err, services.ErrInvalidMFACode) {
		ctrl.services.AuthService.MFAFailed(sess.User.UserName, c.ClientIP())
		response.Fail(c, http.StatusBadRequest, "驗證碼錯誤，請確認手機時間正確，或重新掃描 QR code", nil)
		return
	}
	if err != nil {
		failInternal(c, err, "綁定失敗")
		return
	}
	if sess.MFAState == models.MFA_NEED_ENROLL {
		ctrl.services.AuthService.LoginCompleted(sess.User.UserName, c.ClientIP())
		if !ctrl.rotateSession(c, models.MFA_OK) {
			return
		}
	} else {
		securityNotify(c, "%s 重新綁定了兩步驟驗證（換手機），其他裝置已登出", sess.User.UserName)
	}
	response.Success(c, gin.H{"recovery_codes": codes}, "兩步驟驗證已綁定")
}

// RecoveryCodesHandler 重新產生備用碼（舊的全部作廢），要再輸入一次密碼 + 驗證碼
func (ctrl *AuthController) RecoveryCodesHandler(c *gin.Context) {
	sess := middleware.CurrentSession(c)
	if !ctrl.reauth(c, sess) {
		return
	}
	codes, err := ctrl.services.MFAService.RegenerateRecoveryCodes(sess.UserID)
	if err != nil {
		failInternal(c, err, "產生備用碼失敗")
		return
	}
	securityNotify(c, "%s 重新產生了備用碼（舊的全部作廢）", sess.User.UserName)
	response.Success(c, gin.H{"recovery_codes": codes}, "已產生新的備用碼")
}

// reauth 讀 body 的 {password, code} 再確認一次身分；失敗時已寫好回應，回傳 false
func (ctrl *AuthController) reauth(c *gin.Context, sess *models.Session) bool {
	var req models.ReauthReq
	if !bindJSON(c, &req) {
		return false
	}
	err := ctrl.services.AuthService.VerifyPassword(sess.User.UserName, req.Password, c.ClientIP())
	switch {
	case errors.Is(err, services.ErrLoginLocked):
		response.Fail(c, http.StatusTooManyRequests, "嘗試次數過多，請 15 分鐘後再試", nil)
		return false
	case errors.Is(err, services.ErrInvalidCredentials):
		response.Fail(c, http.StatusBadRequest, "密碼錯誤", nil)
		return false
	case err != nil:
		failInternal(c, err, "驗證失敗")
		return false
	}
	return ctrl.checkMFA(c, sess, req.Code)
}

// checkMFA 驗證 TOTP 或備用碼；錯誤次數跟密碼錯誤共用「帳號 + IP」額度，鎖住時把這個 session 也刪掉
func (ctrl *AuthController) checkMFA(c *gin.Context, sess *models.Session, code string) bool {
	auth, ip := ctrl.services.AuthService, c.ClientIP()
	release, ok := auth.BeginAttempt(sess.User.UserName, ip)
	if !ok {
		response.Fail(c, http.StatusTooManyRequests, "嘗試次數過多，請 15 分鐘後再試", nil)
		return false
	}
	defer release()
	recovery, err := ctrl.services.MFAService.Verify(sess.UserID, code)
	if errors.Is(err, services.ErrInvalidMFACode) {
		if auth.MFAFailed(sess.User.UserName, ip) {
			if sess.MFAState != models.MFA_OK {
				_ = auth.DeleteSessionByID(sess.ID)
			}
			response.Fail(c, http.StatusTooManyRequests, "嘗試次數過多，請 15 分鐘後重新登入", nil)
			return false
		}
		response.Fail(c, http.StatusBadRequest, "驗證碼錯誤", nil)
		return false
	}
	if err != nil {
		failInternal(c, err, "驗證失敗")
		return false
	}
	if recovery {
		securityNotify(c, "%s 使用了一組備用碼通過兩步驟驗證", sess.User.UserName)
	}
	return true
}

// ChangePasswordHandler 改自己的密碼：要舊密碼；成功後其他裝置全部登出，這個裝置換一個新 session
func (ctrl *AuthController) ChangePasswordHandler(c *gin.Context) {
	var req models.ChangePasswordReq
	if !bindJSON(c, &req) {
		return
	}
	user := middleware.CurrentUser(c)
	if err := ctrl.services.AuthService.ChangeOwnPassword(user, req.OldPassword, req.NewPassword, c.ClientIP()); err != nil {
		switch {
		case errors.Is(err, services.ErrLoginLocked):
			response.Fail(c, http.StatusTooManyRequests, "嘗試次數過多，請 15 分鐘後再試", nil)
		case errors.Is(err, services.ErrInvalidCredentials):
			response.Fail(c, http.StatusBadRequest, "舊密碼錯誤", nil)
		case errors.Is(err, bcrypt.ErrPasswordTooLong):
			response.Fail(c, http.StatusBadRequest, "密碼不能超過 72 bytes", nil)
		default:
			failInternal(c, err, "變更密碼失敗")
		}
		return
	}
	securityNotify(c, "%s 變更了自己的密碼，其他裝置已登出", user.UserName)
	if !ctrl.startSession(c, user, models.MFA_OK) {
		return
	}
	response.Success(c, gin.H{}, "密碼已變更")
}

// dropSession 刪掉目前的 session 並清 cookie（刪除失敗只記 log，回應照常）
func (ctrl *AuthController) dropSession(c *gin.Context, sess *models.Session) {
	if err := ctrl.services.AuthService.DeleteSessionByID(sess.ID); err != nil {
		logger.WithTrace(c).WithError(err).Error("刪除 session 失敗")
	}
	setSessionCookie(c, "", -1)
}

// rotateSession 刪掉目前的 session、換一個新的（狀態升級時換 id，舊 cookie 就算被偷也沒用）
func (ctrl *AuthController) rotateSession(c *gin.Context, state string) bool {
	token, err := ctrl.services.AuthService.RotateSession(middleware.CurrentSession(c), state, c.ClientIP(), c.Request.UserAgent())
	return finishSession(c, token, err)
}

// startSession 建立 session 並寫 cookie；失敗時已寫好 500 回應，回傳 false
func (ctrl *AuthController) startSession(c *gin.Context, user *models.User, state string) bool {
	token, err := ctrl.services.AuthService.CreateSession(user, state, c.ClientIP(), c.Request.UserAgent())
	return finishSession(c, token, err)
}

func finishSession(c *gin.Context, token string, err error) bool {
	if errors.Is(err, services.ErrSessionRevoked) {
		setSessionCookie(c, "", -1)
		response.Fail(c, http.StatusUnauthorized, "登入狀態已失效，請重新登入", nil)
		return false
	}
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
