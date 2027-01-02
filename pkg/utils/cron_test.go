package utils

import (
	"strings"
	"testing"
)

// 常見的寫錯方式要有看得懂的說明
func TestParseCronMessages(t *testing.T) {
	for spec, want := range map[string]string{
		"0 0 * * 7": "星期日是 0", "0 0 0 * * *": "現在有 6 個", "CRON_TZ=Asia/Taipei 0 0 * *": "現在有 4 個", "CRON_TZ=Mars/X 0 0 * * *": "不認得的時區",
		"TZ=UTC": "空一格", "99 0 * * *": "排程格式錯誤", "@nope": "排程格式錯誤", "": "現在有 0 個", "CRON_TZ=UTC ": "現在有 0 個",
	} {
		if _, err := ParseCron(spec); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q：%v，要包含 %q", spec, err, want)
		}
	}
	for _, spec := range []string{"@every 10m", "@daily", "CRON_TZ=Asia/Tokyo 0 7 * * 0", "*/7 * * * *"} {
		if _, err := ParseCron(spec); err != nil {
			t.Errorf("%q：%v", spec, err)
		}
	}
}
