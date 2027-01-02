package services

import (
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/q90016200/scheduler-go/config"
	"github.com/q90016200/scheduler-go/internal/models"
)

func TestMatchTOTP(t *testing.T) {
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "t", AccountName: "a"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	code, _ := totp.GenerateCodeCustom(key.Secret(), now, totpOpts)

	step, ok := matchTOTP(key.Secret(), code, now)
	if !ok || step != now.Unix()/totpPeriod {
		t.Fatalf("當下的碼應該對：ok=%v step=%d", ok, step)
	}
	// ±30 秒內還算對（手機時間誤差），回傳的是碼本身所屬的時間片段（防重放靠它）
	if s, ok := matchTOTP(key.Secret(), code, now.Add(30*time.Second)); !ok || s != step {
		t.Fatalf("30 秒後應該還能用：ok=%v step=%d", ok, s)
	}
	if _, ok := matchTOTP(key.Secret(), code, now.Add(2*time.Minute)); ok {
		t.Fatal("2 分鐘後不該還能用")
	}
	if _, ok := matchTOTP(key.Secret(), "000000", now); ok && code != "000000" {
		t.Fatal("錯的碼不該過")
	}
}

func TestEncryptSecretRoundTrip(t *testing.T) {
	config.AppConfig.AppSecret = "test-secret-0123456789abcdef-0123456789"
	enc, err := models.EncryptTOTPSecret("JBSWY3DPEHPK3PXP")
	if err != nil {
		t.Fatal(err)
	}
	if enc == "JBSWY3DPEHPK3PXP" {
		t.Fatal("沒有加密")
	}
	got, err := models.DecryptTOTPSecret(enc)
	if err != nil || got != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("解不回來：%q %v", got, err)
	}
	// 換了 APP_SECRET 就解不開（不會解出錯的東西）
	config.AppConfig.AppSecret = "another-secret-0123456789abcdef-012345"
	if _, err := models.DecryptTOTPSecret(enc); err == nil {
		t.Fatal("換金鑰後應該解不開")
	}
}

func TestRecoveryCodeFormat(t *testing.T) {
	c := newRecoveryCode()
	if len(c) != 11 || c[5] != '-' {
		t.Fatalf("格式不對：%q", c)
	}
	// 使用者輸入時大小寫、空白、- 都不影響
	if hashRecoveryCode(c) != hashRecoveryCode(" "+strings.ToUpper(c[:5])+" "+c[6:]+" ") {
		t.Fatal("正規化後應該相同")
	}
	if newRecoveryCode() == c {
		t.Fatal("兩次產生不該一樣")
	}
}
