package middleware

import (
	"fmt"
	"net/http"
	"net/netip"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/q90016200/scheduler-go/pkg/response"
)

// IPAllowlist 只讓清單內的來源 IP 進來；清單為空就不限制。
// 來源 IP 用 c.ClientIP()：只有 TRUSTED_PROXIES 內的代理送來的 X-Forwarded-For 才會被採用（見 main.go SetTrustedProxies），
// 不然直接用 TCP 連線的 IP，避免被偽造 header 繞過。/healthz 不擋，容器健康檢查才不會壞
func IPAllowlist(allowed []netip.Prefix) gin.HandlerFunc {
	return func(c *gin.Context) {
		if len(allowed) == 0 || c.Request.URL.Path == "/healthz" {
			c.Next()
			return
		}
		ip := c.ClientIP()
		if ipAllowed(allowed, ip) {
			c.Next()
			return
		}
		// 把伺服器看到的 IP 寫出來，設錯時（例如看到的是代理 IP）一眼就知道要改什麼
		msg := fmt.Sprintf("你的 IP（伺服器看到的是 %s）不在允許清單中", ip)
		if strings.HasPrefix(c.Request.URL.Path, "/api") {
			response.Fail(c, http.StatusForbidden, msg, nil)
			return
		}
		c.String(http.StatusForbidden, msg)
		c.Abort()
	}
}

func ipAllowed(allowed []netip.Prefix, ip string) bool {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, p := range allowed {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}
