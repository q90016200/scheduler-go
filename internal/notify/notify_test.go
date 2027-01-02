package notify

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// 連線失敗時回傳的錯誤不可含請求 URL（內含 bot token / webhook 密鑰）
func TestDoErrorOmitsURL(t *testing.T) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "http://127.0.0.1:1/botSECRET123/x", nil)
	if err != nil {
		t.Fatal(err)
	}
	err = do(req)
	if err == nil {
		t.Fatal("預期連線失敗")
	}
	if strings.Contains(err.Error(), "SECRET123") {
		t.Fatalf("錯誤訊息洩漏密鑰: %v", err)
	}
}

// 回歸：對方回一大段錯誤時，失敗通知不能因為超過 Telegram 4096 字上限或非法 UTF-8 而整則被拒收
func TestClip(t *testing.T) {
	got := clip(strings.Repeat("錯", 5000) + "\xff")
	if n := len([]rune(got)); n != 1001 {
		t.Fatalf("長度 %d", n)
	}
	if clip("a\xffb") != "a\uFFFDb" {
		t.Fatal("非法 UTF-8 沒換掉")
	}
}
