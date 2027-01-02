package controllers

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/q90016200/scheduler-go/internal/middleware"
	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/q90016200/scheduler-go/internal/services"
	"github.com/q90016200/scheduler-go/pkg/response"
)

// passkey 回應本身只有幾 KB，限制大小避免被塞大 body
const maxPasskeyBody = 64 << 10

func failPasskey(c *gin.Context, err error, internalMsg string) {
	switch {
	case errors.Is(err, services.ErrPasskeyDisabled):
		response.Fail(c, http.StatusNotFound, err.Error(), nil)
	case errors.Is(err, services.ErrPasskeyFailed):
		response.Fail(c, http.StatusBadRequest, err.Error(), nil)
	case errors.Is(err, services.ErrPasskeyBusy):
		response.Fail(c, http.StatusTooManyRequests, err.Error(), nil)
	default:
		failErr(c, err, "找不到這個 passkey", internalMsg)
	}
}

func readPasskeyBody(c *gin.Context) ([]byte, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxPasskeyBody))
	if err != nil {
		response.Fail(c, http.StatusBadRequest, "請求太大或格式錯誤", nil)
		return nil, false
	}
	return body, true
}

// PasskeyEnabledHandler 登入頁用來決定要不要顯示 passkey 按鈕
func (ctrl *AuthController) PasskeyEnabledHandler(c *gin.Context) {
	response.Success(c, gin.H{"enabled": ctrl.services.PasskeyService.Enabled()}, "成功")
}

func (ctrl *AuthController) PasskeyLoginBeginHandler(c *gin.Context) {
	opts, err := ctrl.services.PasskeyService.BeginLogin()
	if err != nil {
		failPasskey(c, err, "無法開始 passkey 登入")
		return
	}
	response.Success(c, opts, "成功")
}

// PasskeyLoginFinishHandler passkey 本身要求裝置解鎖（使用者驗證），所以成功就是完整登入，不用再輸入密碼或驗證碼
func (ctrl *AuthController) PasskeyLoginFinishHandler(c *gin.Context) {
	body, ok := readPasskeyBody(c)
	if !ok {
		return
	}
	user, passkeyID, err := ctrl.services.PasskeyService.FinishLogin(body)
	if err != nil {
		failPasskey(c, err, "passkey 登入失敗")
		return
	}
	token, err := ctrl.services.AuthService.CreatePasskeySession(user, passkeyID, c.ClientIP(), c.Request.UserAgent())
	if !finishSession(c, token, err) {
		return
	}
	response.Success(c, newMeResp(user, models.MFA_OK), "登入成功")
}

func (ctrl *AuthController) PasskeyListHandler(c *gin.Context) {
	rows, err := ctrl.services.PasskeyService.List(middleware.CurrentUser(c).ID)
	if err != nil {
		failInternal(c, err, "取得 passkey 失敗")
		return
	}
	response.Success(c, rows, "成功")
}

// PasskeyRegisterBeginHandler 新增 passkey 等於多一把能直接登入的鑰匙，所以跟換手機一樣要密碼 + 驗證碼
func (ctrl *AuthController) PasskeyRegisterBeginHandler(c *gin.Context) {
	if !ctrl.reauth(c, middleware.CurrentSession(c)) {
		return
	}
	opts, err := ctrl.services.PasskeyService.BeginRegister(middleware.CurrentUser(c))
	if err != nil {
		failPasskey(c, err, "無法開始新增 passkey")
		return
	}
	response.Success(c, opts, "成功")
}

func (ctrl *AuthController) PasskeyRegisterFinishHandler(c *gin.Context) {
	body, ok := readPasskeyBody(c)
	if !ok {
		return
	}
	name := strings.TrimSpace(c.Query("name"))
	if r := []rune(name); len(r) > 50 {
		name = string(r[:50])
	}
	row, err := ctrl.services.PasskeyService.FinishRegister(middleware.CurrentUser(c), name, body)
	if err != nil {
		failPasskey(c, err, "新增 passkey 失敗")
		return
	}
	securityNotify(c, "%s 新增了 passkey「%s」", middleware.CurrentUser(c).UserName, row.Name)
	response.Success(c, row, "已新增 passkey")
}

func (ctrl *AuthController) PasskeyDeleteHandler(c *gin.Context) {
	if err := ctrl.services.PasskeyService.Delete(middleware.CurrentUser(c).ID, c.Param("id")); err != nil {
		failPasskey(c, err, "刪除 passkey 失敗")
		return
	}
	response.Success(c, gin.H{}, "已刪除")
}
