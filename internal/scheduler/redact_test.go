package scheduler

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/q90016200/scheduler-go/internal/models"
)

func TestHeaderRedactor(t *testing.T) {
	redact := headerRedactor(map[string]string{
		"Authorization": "Bearer abc123456",
		"X-Api-Key":     `k"ey<98765>`,
		"X-Long":        "abc123456-extra",
		"Content-Type":  "application/json",
		"X-Env":         "prod",
	})
	cases := map[string]string{
		`{"Authorization":"Bearer abc123456"}`: `{"Authorization":"[已遮住:Authorization]"}`,
		`token abc123456 rejected`:             `token [已遮住:Authorization] rejected`,
		`abc123456-extra`:                      `[已遮住:X-Long]`,
		`k"ey<98765>`:                          `[已遮住:X-Api-Key]`,
		`{"type":"application/json"}`:          `{"type":"application/json"}`,
		`prod`:                                 `prod`,
	}
	for in, want := range cases {
		if got := redact(in); got != want {
			t.Errorf("redact(%q) = %q, want %q", in, got, want)
		}
	}
	echoed, _ := json.Marshal(map[string]string{"k": `k"ey<98765>`})
	if got, want := redact(string(echoed)), `{"k":"[已遮住:X-Api-Key]"}`; got != want {
		t.Errorf("JSON 跳脫後的值沒遮到: %q, want %q", got, want)
	}
	if got := headerRedactor(nil)("原樣"); got != "原樣" {
		t.Errorf("沒有 headers 時應原樣回傳: %q", got)
	}
}

// 確認執行路徑真的有接上：attempter 回傳的 output 與 errMsg 都要遮過
func TestRunnerAttemptRedacts(t *testing.T) {
	const secret = "Bearer abc123456"
	echo := func(*CronScheduler, context.Context, *models.Task, map[string]string) (string, string, string, bool) {
		return models.EXEC_STATUS_FAILED, "got " + secret, "bad " + secret, true
	}
	status, output, errMsg, retryable := redactedAttempt(echo, map[string]string{"Authorization": secret})(newTestScheduler(), context.Background(), &models.Task{})
	if status != models.EXEC_STATUS_FAILED || !retryable ||
		output != "got [已遮住:Authorization]" || errMsg != "bad [已遮住:Authorization]" {
		t.Errorf("got %q %q %q %v", status, output, errMsg, retryable)
	}
}
