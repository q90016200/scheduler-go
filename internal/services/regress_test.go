package services

import (
	"testing"

	"github.com/q90016200/scheduler-go/internal/models"
)

// 回歸：值不是字串的 headers 執行時會整包被忽略（任務默默不帶 token），存檔時就要擋
func TestNonStringHeadersRejected(t *testing.T) {
	for _, h := range []string{`{"X-Id":1}`, `["a"]`, `"x"`} {
		if _, err := models.RestoreHeaders(h, ""); err == nil {
			t.Errorf("%s 應該回錯", h)
		}
	}
	for _, h := range []string{"", "{}", `{"X-Id":"1"}`} {
		if got, err := models.RestoreHeaders(h, ""); err != nil || got != h {
			t.Errorf("%s: %q %v", h, got, err)
		}
	}
}
