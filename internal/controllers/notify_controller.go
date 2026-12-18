package controllers

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/q90016200/scheduler-go/config"
	"github.com/q90016200/scheduler-go/internal/notify"
	"github.com/q90016200/scheduler-go/pkg/logger"
	"github.com/q90016200/scheduler-go/pkg/response"
)

type NotifyController struct{}

func NewNotifyController() *NotifyController {
	return &NotifyController{}
}

// GetNotifyConfigHandler 只回傳 Telegram 是否已在 .env 設定，絕不回傳 token，
// 供前端在任務表單提醒「設了門檻但沒設定 Telegram，通知不會送出」
func (ctrl *NotifyController) GetNotifyConfigHandler(c *gin.Context) {
	response.Success(c, gin.H{
		"telegram_configured": config.AppConfig.NotifyConfig.TelegramConfigured(),
	}, "成功獲取通知設定狀態")
}

// TestNotifyHandler 同步送一則測試訊息，讓人立刻知道 .env 設對沒（不用等任務真的壞掉）
func (ctrl *NotifyController) TestNotifyHandler(c *gin.Context) {
	if err := notify.Test(c.Request.Context()); err != nil {
		logger.WithTrace(c).WithError(err).Warn("發送測試通知失敗")
		response.Fail(c, http.StatusBadGateway, "發送失敗："+err.Error(), nil)
		return
	}
	response.Success(c, gin.H{}, "測試訊息已送出")
}

// securityNotify 帳號安全事件通知，統一附上 IP
func securityNotify(c *gin.Context, format string, args ...any) {
	notify.Security(fmt.Sprintf(format, args...) + "\nIP：" + c.ClientIP())
}
