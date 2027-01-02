package notify

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/q90016200/scheduler-go/config"
	"github.com/q90016200/scheduler-go/pkg/logger"
)

const timeFmt = "2006-01-02 15:04:05"

// TaskFailed 排程任務連續失敗達門檻
func TaskFailed(taskID, taskName string, failures int, errMsg string) {
	send(taskTopic(), fmt.Sprintf("❌ 任務失敗：%s (#%s)\n連續失敗 %d 次\n時間：%s\n錯誤：%s", taskName, shortID(taskID), failures, time.Now().Format(timeFmt), clip(errMsg)))
}

// clip 錯誤訊息可能是對方回的整段 stack trace；Telegram 一則上限 4096 字、也不收非法 UTF-8，超過會整則被拒收
func clip(s string) string {
	r := []rune(strings.ToValidUTF8(s, "\uFFFD"))
	if len(r) > 1000 {
		return string(r[:1000]) + "…"
	}
	return string(r)
}

// TaskRecovered 發過失敗通知的任務又成功了
func TaskRecovered(taskID, taskName string, failures int) {
	send(taskTopic(), fmt.Sprintf("✅ 任務恢復：%s (#%s)\n先前連續失敗 %d 次\n時間：%s", taskName, shortID(taskID), failures, time.Now().Format(timeFmt)))
}

// Security 安全事件（帳號、任務與允許目標的變更）；text 由呼叫端組好（誰、做了什麼、IP）
func Security(text string) {
	send(securityTopic(), fmt.Sprintf("🔐 安全通知：%s\n時間：%s", text, time.Now().Format(timeFmt)))
}

func taskTopic() string     { return config.AppConfig.NotifyConfig.TelegramTaskTopicID }
func securityTopic() string { return config.AppConfig.NotifyConfig.TelegramSecurityTopicID }

// Test 同步送測試訊息到任務、安全兩個 topic（相同就只送一次），錯誤直接回給呼叫端（給「發送測試訊息」按鈕用）
func Test(ctx context.Context) error {
	if !config.AppConfig.NotifyConfig.TelegramConfigured() {
		return errors.New("尚未設定 TELEGRAM_BOT_TOKEN / TELEGRAM_CHAT_ID")
	}
	if err := sendTelegram(ctx, taskTopic(), "🔔 測試訊息：任務通知會送到這裡"); err != nil {
		return fmt.Errorf("任務 topic：%w", err)
	}
	if securityTopic() != taskTopic() {
		if err := sendTelegram(ctx, securityTopic(), "🔔 測試訊息：安全通知會送到這裡"); err != nil {
			return fmt.Errorf("安全 topic：%w", err)
		}
	}
	return nil
}

// send 背景送出；失敗只記 log，不重試、不影響呼叫端（比照 logExecution 的取捨）。
// ponytail: goroutine 沒追蹤，關機那一刻的通知可能被截斷
func send(topic, text string) {
	if !config.AppConfig.NotifyConfig.TelegramConfigured() {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := sendTelegram(ctx, topic, text); err != nil {
			logger.Log.WithError(err).Error("發送 Telegram 通知失敗")
		}
	}()
}

// sendTelegram topic 為空就送到群組主畫面
func sendTelegram(ctx context.Context, topic, text string) error {
	cfg := config.AppConfig.NotifyConfig
	return SendTo(ctx, cfg.TelegramBotToken, cfg.TelegramChatID, topic, text)
}

// SendTo 用指定的 bot 同步送出一則訊息（每日比對用自己的 bot 與聊天室）
func SendTo(ctx context.Context, token, chatID, topic, text string) error {
	form := url.Values{"chat_id": {chatID}, "text": {text}}
	if topic != "" {
		form.Set("message_thread_id", topic)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://api.telegram.org/bot"+token+"/sendMessage", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return do(req)
}

// do 送出請求；*url.Error 的 Error() 含完整 URL（bot token 在路徑裡），只保留底層錯誤，避免密鑰進 log
func do(req *http.Request) error {
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			return fmt.Errorf("telegram API 請求失敗: %w", ue.Err)
		}
		return fmt.Errorf("telegram API 請求失敗: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("telegram API 回應非 2xx: %d", resp.StatusCode)
	}
	return nil
}

func shortID(id string) string {
	if len(id) > 6 {
		return id[len(id)-6:]
	}
	return id
}
