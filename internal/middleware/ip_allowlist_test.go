package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/q90016200/scheduler-go/config"
)

func TestIPAllowlist(t *testing.T) {
	gin.SetMode(gin.TestMode)
	allowed, err := config.ParsePrefixes("10.0.0.0/8, 203.0.113.7")
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name       string
		allowed    bool // 是否設定清單
		remoteAddr string
		xff        string
		path       string
		want       int
	}{
		{"清單為空不限制", false, "198.51.100.1:1234", "", "/api/x", 200},
		{"CIDR 內", true, "10.1.2.3:1234", "", "/api/x", 200},
		{"單一 IP", true, "203.0.113.7:1234", "", "/", 200},
		{"IPv4-mapped IPv6", true, "[::ffff:10.1.2.3]:1234", "", "/api/x", 200},
		{"清單外", true, "198.51.100.1:1234", "", "/api/x", 403},
		{"偽造 X-Forwarded-For 無效（沒有信任的代理）", true, "198.51.100.1:1234", "10.1.2.3", "/api/x", 403},
		{"healthz 不擋", true, "198.51.100.1:1234", "", "/healthz", 200},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := gin.New()
			if err := r.SetTrustedProxies(nil); err != nil {
				t.Fatal(err)
			}
			var list = allowed
			if !tc.allowed {
				list = nil
			}
			r.Use(IPAllowlist(list))
			r.GET("/*any", func(c *gin.Context) { c.Status(200) })

			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.RemoteAddr = tc.remoteAddr
			if tc.xff != "" {
				req.Header.Set("X-Forwarded-For", tc.xff)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("got %d want %d: %s", w.Code, tc.want, w.Body.String())
			}
		})
	}
}

func TestParsePrefixesRejectsGarbage(t *testing.T) {
	if _, err := config.ParsePrefixes("10.0.0.0/8,not-an-ip"); err == nil {
		t.Fatal("expected error")
	}
}
