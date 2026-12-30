package services

import (
	"context"
	"errors"
	"testing"

	"github.com/q90016200/scheduler-go/internal/models"
)

// 存檔時就要擋 Host header（自訂與簽名），不要等到執行才失敗
func TestHostHeaderRejectedOnSave(t *testing.T) {
	const want = "不能自訂 Host header，請把主機名稱直接寫在 endpoint"
	err := checkTaskTarget(context.Background(), "http", "http://a.test", `{"hOsT":"evil.test"}`)
	if !errors.Is(err, ErrBadInput) || err.Error() != want {
		t.Errorf("自訂 header: %v", err)
	}
	_, err = prepareSign(models.SignConfig{Secret: "k", Template: "x", Headers: `{"Host":"evil.test","X-Sig":"{{signature}}"}`}, "")
	if !errors.Is(err, ErrBadInput) || err.Error() != want {
		t.Errorf("簽名 header: %v", err)
	}
}

func TestSameTarget(t *testing.T) {
	cases := []struct {
		oldType, oldEndpoint, newType, newEndpoint string
		want                                       bool
	}{
		{"http", "https://api.foo.com/a", "http", "https://api.foo.com/b?x=1", true},
		{"http", "https://API.foo.com/a", "http", "https://api.foo.com/a", true},
		{"http", "https://api.foo.com/a", "http", "https://evil.foo.com/a", false},
		{"http", "https://api.foo.com/a", "http", "http://api.foo.com/a", false},
		{"http", "https://api.foo.com/a", "http", "https://api.foo.com:8443/a", false},
		{"http", "https://api.foo.com/a", "http", "https://api.foo.com@evil.com/a", false},
		{"http", "https://api.foo.com/a", "rpc", "api.foo.com:443", false},
		{"rpc", "10.0.0.1:50051", "rpc", "10.0.0.1:50051", true},
		{"rpc", "10.0.0.1:50051", "rpc", "10.0.0.2:50051", false},
	}
	for _, c := range cases {
		if got := sameTarget(c.oldType, c.oldEndpoint, c.newType, c.newEndpoint); got != c.want {
			t.Errorf("sameTarget(%s %s, %s %s) = %v, want %v", c.oldType, c.oldEndpoint, c.newType, c.newEndpoint, got, c.want)
		}
	}
}
